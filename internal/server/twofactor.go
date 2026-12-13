package server

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nitka/internal/store"
	"nitka/internal/totp"
)

const (
	challengeTTL = 5 * time.Minute
	backupCodes  = 10
)

func (s *Server) routesTwoFactor() {
	s.mux.HandleFunc("POST /api/v1/auth/code", s.signInCode)
	s.mux.HandleFunc("GET /api/v1/account/2fa", s.signedIn(s.twoFactorState))
	s.mux.HandleFunc("POST /api/v1/account/2fa/setup", s.signedIn(s.setupTwoFactor))
	s.mux.HandleFunc("POST /api/v1/account/2fa/enable", s.signedIn(s.enableTwoFactor))
	s.mux.HandleFunc("POST /api/v1/account/2fa/disable", s.signedIn(s.disableTwoFactor))
	s.mux.HandleFunc("POST /api/v1/account/2fa/codes", s.signedIn(s.newBackupCodes))
	s.mux.HandleFunc("POST /api/v1/members/{id}/reset-2fa", s.admin(s.resetTwoFactor))
	s.mux.HandleFunc("GET /api/v1/settings/2fa", s.admin(s.requirement))
	s.mux.HandleFunc("POST /api/v1/settings/2fa", s.admin(s.setRequirement))
}

// signIn starts a session, or first asks for the code when the member has
// two-factor sign-in on.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !u.TwoFactor {
		s.openSession(w, r, u)
		return
	}
	token, err := newToken()
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := store.CreateChallenge(r.Context(), s.store.DB(), tokenHash(token), u.ID, s.space.ID, time.Now().Add(challengeTTL)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"two_factor": true, "challenge": token})
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.loginFails.reset(loginKey(u.Login, s.clientIP(r)))
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": userJSON{u.Login, u.Role}})
}

func (s *Server) signInCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if !decode(w, r, &in) || s.tooMany(w, r, "") {
		return
	}
	ctx, hash := r.Context(), tokenHash(in.Challenge)
	u, err := store.ChallengeUser(ctx, s.store.DB(), s.space.ID, hash)
	if err != nil {
		s.fail(w, err)
		return
	}
	if u == nil {
		writeError(w, http.StatusUnauthorized, "the sign-in has expired, sign in again")
		return
	}
	if s.tooMany(w, r, u.Login) || !s.secondFactor(w, r, u, in.Code) {
		return
	}
	if err := store.DeleteChallenge(ctx, s.store.DB(), hash); err != nil {
		s.fail(w, err)
		return
	}
	s.openSession(w, r, u)
}

// secondFactor checks a code from the app or a backup code and uses it up;
// on a wrong one it answers and counts a failure.
func (s *Server) secondFactor(w http.ResponseWriter, r *http.Request, u *store.User, code string) bool {
	ok, err := s.useCode(r.Context(), u.ID, code)
	if err != nil {
		s.fail(w, err)
		return false
	}
	if !ok {
		s.failed(r, u.Login)
		writeError(w, http.StatusUnauthorized, "wrong code")
	}
	return ok
}

func (s *Server) useCode(ctx context.Context, userID int64, code string) (bool, error) {
	code = strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code)))
	if len(code) != 6 {
		return store.UseBackupCode(ctx, s.store.DB(), userID, tokenHash(code))
	}
	sealed, err := store.TOTP(ctx, s.store.DB(), userID)
	if err != nil || sealed == nil || s.box == nil {
		return false, err
	}
	secret, err := s.box.Open(sealed)
	if err != nil {
		return false, err
	}
	step := totp.Check(secret, code, time.Now())
	if step == 0 {
		return false, nil
	}
	return store.UseTOTPStep(ctx, s.store.DB(), userID, step)
}

// makeBackupCodes returns new codes as people see them and their hashes.
func makeBackupCodes() (codes, hashes []string) {
	for range backupCodes {
		c := strings.ToLower(rand.Text()[:8])
		codes = append(codes, c[:4]+"-"+c[4:])
		hashes = append(hashes, tokenHash(c))
	}
	return codes, hashes
}

func (s *Server) twoFactorState(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), userOf(r)
	left, err := store.BackupCodesLeft(ctx, s.store.DB(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	required, err := store.Require2FA(ctx, s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"on": u.TwoFactor, "codes_left": left, "required": required})
}

func (s *Server) setupTwoFactor(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	if u.TwoFactor {
		writeError(w, http.StatusConflict, "two-factor sign-in is already on")
		return
	}
	if s.box == nil {
		writeError(w, http.StatusServiceUnavailable, "two-factor sign-in needs the wiki key")
		return
	}
	secret := totp.NewSecret()
	if err := store.SetPendingTOTP(r.Context(), s.store.DB(), u.ID, s.box.Seal(secret)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secret": totp.Text(secret), "uri": totp.URI(secret, "Nitka", u.Login+"@"+r.Host)})
}

func (s *Server) enableTwoFactor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	ctx, u := r.Context(), userOf(r)
	if !decode(w, r, &in) || s.tooMany(w, r, u.Login) {
		return
	}
	sealed, err := store.PendingTOTP(ctx, s.store.DB(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if sealed == nil || s.box == nil {
		writeError(w, http.StatusBadRequest, "start the setup again")
		return
	}
	secret, err := s.box.Open(sealed)
	if err != nil {
		s.fail(w, err)
		return
	}
	step := totp.Check(secret, in.Code, time.Now())
	if step == 0 {
		s.failed(r, u.Login)
		writeError(w, http.StatusBadRequest, "wrong code, check that the time on your phone is right")
		return
	}
	codes, hashes := makeBackupCodes()
	if err := s.store.Tx(ctx, func(db store.DB) error { return store.EnableTOTP(ctx, db, u.ID, step, hashes) }); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "account.2fa_on", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"codes": codes})
}

// confirmed checks the password and a code of the member who asks to change
// their two-factor sign-in.
func (s *Server) confirmed(w http.ResponseWriter, r *http.Request) bool {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	u := userOf(r)
	if !decode(w, r, &in) || s.tooMany(w, r, u.Login) {
		return false
	}
	if !u.TwoFactor {
		writeError(w, http.StatusBadRequest, "two-factor sign-in is off")
		return false
	}
	hash, err := store.PasswordHash(r.Context(), s.store.DB(), u.ID)
	if err != nil {
		s.fail(w, err)
		return false
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		s.failed(r, u.Login)
		writeError(w, http.StatusBadRequest, "the password is wrong")
		return false
	}
	return s.secondFactor(w, r, u, in.Code)
}

func (s *Server) disableTwoFactor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	required, err := store.Require2FA(ctx, s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if required {
		writeError(w, http.StatusForbidden, "two-factor sign-in is required in this wiki")
		return
	}
	if !s.confirmed(w, r) {
		return
	}
	if err := store.DisableTOTP(ctx, s.store.DB(), userOf(r).ID); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "account.2fa_off", "", "")
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) newBackupCodes(w http.ResponseWriter, r *http.Request) {
	if !s.confirmed(w, r) {
		return
	}
	codes, hashes := makeBackupCodes()
	ctx := r.Context()
	if err := s.store.Tx(ctx, func(db store.DB) error { return store.SetBackupCodes(ctx, db, userOf(r).ID, hashes) }); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "account.backup_codes", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"codes": codes})
}

// resetTwoFactor lets a member who lost their phone and backup codes in again
// with the password alone.
func (s *Server) resetTwoFactor(w http.ResponseWriter, r *http.Request) {
	u := s.target(w, r)
	if u == nil {
		return
	}
	if u.ID == userOf(r).ID {
		writeError(w, http.StatusBadRequest, "turn it off in your own settings")
		return
	}
	if err := store.DisableTOTP(r.Context(), s.store.DB(), u.ID); err != nil {
		s.fail(w, err)
		return
	}
	s.note(r, "", "member.reset_2fa", u.Login, "")
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (s *Server) requirement(w http.ResponseWriter, r *http.Request) {
	required, err := store.Require2FA(r.Context(), s.store.DB(), s.space.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"required": required})
}

// setRequirement makes members sign in with two factors, or lets them not.
func (s *Server) setRequirement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Required bool `json:"required"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Required && !userOf(r).TwoFactor {
		writeError(w, http.StatusBadRequest, "turn on two-factor sign-in for yourself first")
		return
	}
	if err := store.SetRequire2FA(r.Context(), s.store.DB(), s.space.ID, in.Required); err != nil {
		s.fail(w, err)
		return
	}
	detail := "optional"
	if in.Required {
		detail = "required"
	}
	s.note(r, "", "settings.2fa", "", detail)
	writeJSON(w, http.StatusOK, map[string]any{"required": in.Required})
}

// due reports whether the member has to turn on two-factor sign-in before
// doing anything else.
func (s *Server) due(ctx context.Context, u *store.User) (bool, error) {
	if u.TwoFactor {
		return false, nil
	}
	return store.Require2FA(ctx, s.store.DB(), s.space.ID)
}
