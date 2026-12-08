// Package mirror sends the wiki repository to an outside git host. Sending is
// one way: the branch there is overwritten with the wiki's own.
package mirror

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"nitka/internal/gitrepo"
)

const (
	AuthHTTPS = "https"
	AuthSSH   = "ssh"

	timeout = 2 * time.Minute
)

// Target is a remote with its secrets in the clear.
type Target struct {
	URL      string
	Auth     string
	Username string
	Token    string
	SSHKey   []byte
}

// Git runs git against remotes. KnownHosts keeps host keys of SSH remotes,
// learned on the first connection.
type Git struct {
	KnownHosts string
	// Protocols git may use, as in GIT_ALLOW_PROTOCOL; tests add "file".
	Protocols string
}

// AuthOf validates a remote address and tells how to sign in to it.
func AuthOf(raw string) (string, error) {
	if strings.HasPrefix(raw, "-") || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("this is not a git address")
	}
	if i := strings.Index(raw, "://"); i >= 0 {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || strings.HasPrefix(u.Host, "-") || strings.Trim(u.Path, "/") == "" {
			return "", errors.New("this is not a git address")
		}
		switch u.Scheme {
		case "https":
			if u.User != nil {
				return "", errors.New("put the login and token into their own fields, not into the address")
			}
			return AuthHTTPS, nil
		case "ssh":
			return AuthSSH, nil
		}
		return "", errors.New("use an https:// or SSH address")
	}
	// The short SSH form: git@host:owner/repo.git
	host, path, ok := strings.Cut(raw, ":")
	if !ok || path == "" || host == "" || strings.Contains(host, "/") {
		return "", errors.New("use an https:// or SSH address")
	}
	if _, h, found := strings.Cut(host, "@"); found && (h == "" || strings.HasPrefix(h, "-")) {
		return "", errors.New("this is not a git address")
	}
	return AuthSSH, nil
}

// NewKey makes an SSH key pair: the private key in OpenSSH form and the
// public one as a line for the git host.
func NewKey() ([]byte, string, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "nitka")
	if err != nil {
		return nil, "", err
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil, "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " nitka"
	return pem.EncodeToMemory(block), line, nil
}

// Push overwrites the main branch of the remote with commit.
func (g *Git) Push(ctx context.Context, repo *gitrepo.Repo, t Target, commit string) error {
	_, err := g.run(ctx, repo, t, "push", "--force", "--quiet", t.URL, commit+":"+gitrepo.Branch)
	return err
}

// Check connects to the remote without changing it.
func (g *Git) Check(ctx context.Context, repo *gitrepo.Repo, t Target) error {
	_, err := g.run(ctx, repo, t, "ls-remote", "--quiet", t.URL, gitrepo.Branch)
	return err
}

func (g *Git) run(ctx context.Context, repo *gitrepo.Repo, t Target, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	protocols := g.Protocols
	if protocols == "" {
		protocols = "https:ssh"
	}
	// Credential helpers of the machine are switched off: only the saved
	// token or key may be used.
	cfg := [][2]string{{"credential.helper", ""}, {"core.askPass", ""}}
	env := []string{
		"GIT_DIR=" + repo.Dir, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=" + protocols,
		"GIT_ASKPASS=", "SSH_ASKPASS=",
	}
	switch t.Auth {
	case AuthHTTPS:
		if t.Token != "" {
			basic := base64.StdEncoding.EncodeToString([]byte(t.Username + ":" + t.Token))
			cfg = append(cfg, [2]string{"http.extraHeader", "Authorization: Basic " + basic})
		}
	case AuthSSH:
		if len(t.SSHKey) == 0 {
			return nil, errors.New("there is no SSH key")
		}
		key, err := os.CreateTemp("", "nitka-key-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(key.Name())
		_, err = key.Write(t.SSHKey)
		if cerr := key.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
		env = append(env, "GIT_SSH_COMMAND=ssh -F /dev/null -i "+quote(key.Name())+
			" -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=20 -o LogLevel=ERROR"+
			" -o StrictHostKeyChecking=accept-new -o UserKnownHostsFile="+quote(g.KnownHosts))
	}
	env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(cfg)))
	for i, kv := range cfg {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}

	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repo.Dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("the git host did not answer in time")
		}
		return nil, errors.New(message(stderr.String(), err))
	}
	return stdout.Bytes(), nil
}

// message keeps what git said about the failure, without hints. A rejected
// token makes git ask for a login, which it may not, so it says just that.
func message(stderr string, err error) string {
	if strings.Contains(stderr, "terminal prompts disabled") {
		return "the git host did not accept the login and token, or there is no such repository"
	}
	var lines []string
	for l := range strings.SplitSeq(stderr, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "hint:") {
			continue
		}
		lines = append(lines, l)
	}
	msg := strings.Join(lines, " ")
	if msg == "" {
		msg = err.Error()
	}
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	return msg
}

func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
