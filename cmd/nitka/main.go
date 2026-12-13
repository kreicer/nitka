// Command nitka is the wiki server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	neturl "net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"nitka/internal/backup"
	"nitka/internal/core"
	"nitka/internal/files"
	"nitka/internal/gitrepo"
	"nitka/internal/mirror"
	"nitka/internal/page"
	"nitka/internal/secret"
	"nitka/internal/server"
	"nitka/internal/store"
	"nitka/internal/web"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

const usage = `usage: nitka serve [-addr :8080]
       nitka backup                        make a backup now and print its path
       nitka restore [-force] ARCHIVE      restore a backup into this server; stop the server first
       nitka admin reset-password LOGIN   print a one-time link to set a new password
       nitka version
       nitka dev <command> [flags]

commands:
  create   -title T [-domain D] [-body-file F] [-dep ID]...   create a page
  edit     ID [-title T] [-body-file F] [-summary S] [-answer Q]... [-add-dep ID] [-remove-dep ID]
  move     ID DOMAIN                                         move a page to another domain
  delete   ID
  ack      ID DEP                                            mark page current with respect to DEP
  show     ID                                                print the page file
  list     [-outdated]                                       list pages
  log                                                        list commits
  process                                                    process new commits
  rebuild                                                    rebuild the index from git
  seed                                                       fill an empty space with sample pages

environment:
  NITKA_DATABASE_URL   PostgreSQL connection string (required)
  NITKA_DATABASE_PASSWORD_FILE  file with the database password, put into NITKA_DATABASE_URL
  NITKA_DATA           folder for the wiki's own files: attachments, its key, SSH host keys (default data)
  NITKA_REPO           bare repository path (default $NITKA_DATA/main.git)
  NITKA_USER           login of the acting user (default admin)
  NITKA_URL            address of the wiki for printed links, e.g. https://wiki.example.com
  NITKA_S3_URL         S3 for attachments instead of $NITKA_DATA/files, e.g. http://localhost:7070
  NITKA_S3_ACCESS_KEY, NITKA_S3_SECRET_KEY
  NITKA_S3_BUCKET      bucket name (default nitka), created if missing
  NITKA_S3_REGION      (default us-east-1)
  NITKA_TRUST_PROXY    set to 1 behind a reverse proxy: take client addresses from X-Forwarded-For
  NITKA_MAX_UPLOAD_MB  largest attachment in megabytes (default 25)
  NITKA_BACKUP_DIR     folder for backups (default backups)
`

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	var err error
	switch {
	case len(os.Args) >= 2 && os.Args[1] == "serve":
		err = serve(os.Args[2:])
	case len(os.Args) == 2 && os.Args[1] == "backup":
		err = makeBackup(context.Background())
	case len(os.Args) >= 3 && os.Args[1] == "restore":
		err = restore(context.Background(), os.Args[2:])
	case len(os.Args) == 4 && os.Args[1] == "admin" && os.Args[2] == "reset-password":
		err = resetPassword(context.Background(), os.Args[3])
	case len(os.Args) == 2 && os.Args[1] == "version":
		fmt.Println(version)
	case len(os.Args) >= 3 && os.Args[1] == "dev":
		err = run(context.Background(), os.Args[2], os.Args[3:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// processInterval is how often the server picks up commits made outside it
// (dev commands) and looks for commits to send to the git remote.
const processInterval = 5 * time.Second

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", env("NITKA_ADDR", ":8080"), "listen address")
	fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	s, closeFn, err := openSpace(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	s.Log = log
	if err := s.Process(ctx); err != nil {
		return err
	}
	if err := s.EnsureAgentsGuide(ctx); err != nil {
		return err
	}
	go func() {
		t := time.NewTicker(processInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := s.Process(ctx); err != nil && ctx.Err() == nil {
					log.Error("process", "err", err)
				}
			}
		}
	}()

	ui := web.UI()
	if ui == nil {
		log.Warn("web UI is not built, serving API only")
	}
	h, err := server.New(s, s.Store, ui, log)
	if err != nil {
		return err
	}
	box, err := secret.Load(secretFile())
	if err != nil {
		return err
	}
	h.SetBox(box)
	h.SetTrustProxy(os.Getenv("NITKA_TRUST_PROXY") != "")
	builtin, err := builtinFiles(ctx)
	if err != nil {
		return err
	}
	if err := setupFiles(ctx, h, builtin, log); err != nil {
		return err
	}
	b := newBackup(s, builtin, log)
	h.SetBackups(ctx, b)
	go b.Run(ctx, time.Minute)
	m := &mirror.Syncer{
		Space: s.ID, Repo: s.Repo, Store: s.Store, Box: box, Log: log,
		Git: &mirror.Git{KnownHosts: filepath.Join(dataDir(), "known_hosts")},
	}
	h.SetMirror(m)
	go m.Run(ctx, processInterval)
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	log.Info("listening", "addr", *addr, "version", version)
	if has, err := store.HasMembers(ctx, s.Store.DB(), s.ID); err == nil && !has {
		link := h.SetupPath()
		if base := strings.TrimRight(os.Getenv("NITKA_URL"), "/"); base != "" {
			link = base + link
		}
		log.Warn("the wiki has no admin yet: open the setup link to create one; it changes on every start", "setup", link)
	}
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// collectInterval is how often files nothing links to are looked for.
const collectInterval = time.Hour

// builtinFiles is the built-in storage: the files folder in the data folder,
// or the S3 of the server when NITKA_S3_URL is set.
func builtinFiles(ctx context.Context) (files.Blobs, error) {
	addr := os.Getenv("NITKA_S3_URL")
	if addr == "" {
		return files.Dir(filepath.Join(dataDir(), "files")), nil
	}
	return files.OpenS3(ctx, addr, os.Getenv("NITKA_S3_ACCESS_KEY"), os.Getenv("NITKA_S3_SECRET_KEY"),
		env("NITKA_S3_BUCKET", "nitka"), env("NITKA_S3_REGION", "us-east-1"))
}

// setupFiles turns attachments on; an admin may move them to an external S3
// from the web.
func setupFiles(ctx context.Context, h *server.Server, builtin files.Blobs, log *slog.Logger) error {
	maxMB, err := strconv.Atoi(env("NITKA_MAX_UPLOAD_MB", "25"))
	if err != nil || maxMB < 1 {
		return fmt.Errorf("NITKA_MAX_UPLOAD_MB must be a positive number of megabytes")
	}
	h.SetFiles(builtin, int64(maxMB)<<20)
	if err := h.StartFiles(ctx); err != nil {
		return err
	}
	go func() {
		t := time.NewTicker(collectInterval)
		defer t.Stop()
		for {
			if err := h.CollectFiles(ctx); err != nil && ctx.Err() == nil {
				log.Error("collect files", "err", err)
			}
			if err := h.PruneAudit(ctx); err != nil && ctx.Err() == nil {
				log.Error("prune audit log", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	return nil
}

// resetPassword is for an admin who cannot sign in: the link works like the
// one an admin hands out in the web.
func resetPassword(ctx context.Context, login string) error {
	s, closeFn, err := openSpace(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	u, err := store.MemberByLogin(ctx, s.Store.DB(), s.ID, login)
	if err != nil {
		return err
	}
	if u == nil {
		return fmt.Errorf("no member with login %q", login)
	}
	path, err := server.NewResetLink(ctx, s.Store, s.ID, u.ID, 0)
	if err != nil {
		return err
	}
	if err := store.AddAudit(ctx, s.Store.DB(), s.ID, store.AuditEntry{Action: "member.password_link", Target: u.Login, Detail: "command line"}); err != nil {
		return err
	}
	if base := strings.TrimRight(os.Getenv("NITKA_URL"), "/"); base != "" {
		fmt.Println(base + path)
	} else {
		fmt.Println(path)
		fmt.Fprintln(os.Stderr, "open it on the address of your wiki; it works once, for 24 hours")
	}
	return nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// databaseURL is NITKA_DATABASE_URL with the password from
// NITKA_DATABASE_PASSWORD_FILE when that is set.
func databaseURL() (string, error) {
	raw := os.Getenv("NITKA_DATABASE_URL")
	if raw == "" {
		return "", errors.New("NITKA_DATABASE_URL is not set")
	}
	file := os.Getenv("NITKA_DATABASE_PASSWORD_FILE")
	if file == "" {
		return raw, nil
	}
	pw, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	u, err := neturl.Parse(raw)
	if err != nil || u.User == nil {
		return "", errors.New("NITKA_DATABASE_URL must look like postgres://user@host/db when NITKA_DATABASE_PASSWORD_FILE is set")
	}
	u.User = neturl.UserPassword(u.User.Username(), strings.TrimSpace(string(pw)))
	return u.String(), nil
}

func dataDir() string    { return env("NITKA_DATA", "data") }
func secretFile() string { return filepath.Join(dataDir(), "secret.key") }
func repoPath() string   { return env("NITKA_REPO", filepath.Join(dataDir(), "main.git")) }

func newBackup(s *core.Space, builtin files.Blobs, log *slog.Logger) *backup.Backup {
	return &backup.Backup{
		Store: s.Store, Repo: s.Repo, Files: builtin, SecretFile: secretFile(),
		Dir: env("NITKA_BACKUP_DIR", "backups"), Log: log,
	}
}

func makeBackup(ctx context.Context) error {
	s, closeFn, err := openSpace(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	builtin, err := builtinFiles(ctx)
	if err != nil {
		return err
	}
	b := newBackup(s, builtin, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := b.Make(ctx); err != nil {
		return err
	}
	st, err := store.GetBackupSettings(ctx, s.Store.DB())
	if err != nil {
		return err
	}
	fmt.Println(filepath.Join(b.Dir, st.LastFile))
	return nil
}

func restore(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	force := fs.Bool("force", false, "replace a wiki that already has users")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("usage: nitka restore [-force] ARCHIVE")
	}
	url, err := databaseURL()
	if err != nil {
		return err
	}
	builtin, err := builtinFiles(ctx)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	return backup.Restore(ctx, fs.Arg(0), backup.Target{
		DatabaseURL: url, RepoDir: repoPath(), Files: builtin, SecretFile: secretFile(), Force: *force, Log: log,
	})
}

func openSpace(ctx context.Context) (*core.Space, func(), error) {
	url, err := databaseURL()
	if err != nil {
		return nil, nil, err
	}
	repoPath := repoPath()
	repo, err := gitrepo.Init(ctx, repoPath)
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(ctx, url)
	if err != nil {
		return nil, nil, err
	}
	sp, err := st.EnsureSpace(ctx, "main", repoPath)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	s := &core.Space{ID: sp.ID, Repo: repo, Store: st, System: gitrepo.Identity{Name: "nitka", Email: "nitka@nitka.local"}}
	return s, st.Close, nil
}

func readBody(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	return string(b), err
}

func run(ctx context.Context, cmd string, args []string) error {
	s, closeFn, err := openSpace(ctx)
	if err != nil {
		return err
	}
	defer closeFn()
	user := env("NITKA_USER", "admin")
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)

	switch cmd {
	case "create":
		title := fs.String("title", "", "")
		domain := fs.String("domain", "", "")
		bodyFile := fs.String("body-file", "", "")
		var deps multi
		fs.Var(&deps, "dep", "")
		fs.Parse(args)
		body, err := readBody(*bodyFile)
		if err != nil {
			return err
		}
		id, err := s.Create(ctx, user, core.NewPage{Title: *title, Domain: *domain, Body: body, DependsOn: deps})
		if err != nil {
			return err
		}
		fmt.Println(id)

	case "edit":
		if len(args) < 1 {
			return errors.New("edit: page id required")
		}
		title := fs.String("title", "", "")
		bodyFile := fs.String("body-file", "", "")
		summary := fs.String("summary", "", "")
		var add, remove, answers multi
		fs.Var(&answers, "answer", "")
		fs.Var(&add, "add-dep", "")
		fs.Var(&remove, "remove-dep", "")
		fs.Parse(args[1:])
		body, err := readBody(*bodyFile)
		if err != nil {
			return err
		}
		return s.Update(ctx, user, args[0], "Edited page", func(base string, p *page.Page) error {
			if *title != "" {
				p.Title = *title
			}
			if *bodyFile != "" {
				p.Body = body
			}
			if *summary != "" {
				p.Summary = *summary
			}
			if len(answers) > 0 {
				p.Answers = answers
			}
			for _, d := range remove {
				for i, x := range p.DependsOn {
					if x.ID == d {
						p.DependsOn = append(p.DependsOn[:i], p.DependsOn[i+1:]...)
						break
					}
				}
			}
			for _, d := range add {
				if _, _, err := s.Find(ctx, base, d); err != nil {
					return fmt.Errorf("dependency %s: %w", d, err)
				}
				p.DependsOn = append(p.DependsOn, page.Dependency{ID: d, Reviewed: base})
			}
			return nil
		})

	case "move":
		if len(args) != 2 {
			return errors.New("move: ID DOMAIN required")
		}
		return s.Update(ctx, user, args[0], "Moved page to domain "+args[1], func(_ string, p *page.Page) error {
			p.Domain = args[1]
			return nil
		})

	case "delete":
		if len(args) != 1 {
			return errors.New("delete: ID required")
		}
		return s.Delete(ctx, user, args[0])

	case "ack":
		if len(args) != 2 {
			return errors.New("ack: ID DEP required")
		}
		return s.Ack(ctx, user, args[0], args[1])

	case "show":
		if len(args) != 1 {
			return errors.New("show: ID required")
		}
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		p, path, err := s.Find(ctx, head, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("# %s\n%s", path, p.Format())

	case "list":
		outdated := fs.Bool("outdated", false, "")
		fs.Parse(args)
		if err := s.Process(ctx); err != nil {
			return err
		}
		ps, err := store.ListPages(ctx, s.Store.DB(), s.ID, *outdated)
		if err != nil {
			return err
		}
		for _, p := range ps {
			fmt.Printf("%s  %-17s  %s\n", p.ID, p.Freshness, p.Path)
			for _, d := range p.DependsOn {
				if d.State != page.StateOK {
					fmt.Printf("    %s: %s\n", d.ID, d.State)
				}
			}
		}

	case "log":
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		lines, err := s.Repo.Log(ctx, head)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Println(l)
		}

	case "process":
		return s.Process(ctx)

	case "rebuild":
		return s.Rebuild(ctx)

	case "seed":
		return seed(ctx, s, user)

	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	return nil
}
