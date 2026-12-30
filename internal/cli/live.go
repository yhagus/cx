package cli

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const refreshMethod = "account/chatgptAuthTokens/refresh"

var errLoginUnknown = errors.New("could not verify the switched login or resume the chat, closing the connection")

// Keep only the identity on the bridge. Access tokens travel over the private
// app-server pipes and never belong in the registry or terminal messages.
type liveIdentity struct {
	loginHash, workspace string
}

type authTokens struct {
	AccessToken string `json:"accessToken"`
	AccountID   string `json:"chatgptAccountId"`
	Plan        string `json:"chatgptPlanType,omitempty"`
}

func (user accountDetails) identity() liveIdentity {
	if user.Account == nil || user.Account.Type != "chatgpt" {
		return liveIdentity{}
	}
	return liveIdentity{loginHash(user.Account.Email), user.WorkspaceRouting.ChatGPTAccountID}
}

func (s *state) credentials(ctx context.Context, name string, expected liveIdentity, renew bool) (authTokens, error) {
	var tokens authTokens
	err := s.withAccount(ctx, name, renew, func(r rpc, user accountDetails) error {
		id := user.identity()
		if id.loginHash == "" || id.loginHash != expected.loginHash || id.workspace == "" || (expected.workspace != "" && id.workspace != expected.workspace) {
			return errors.New("cannot confirm profile identity")
		}
		var auth struct{ AuthMethod, AuthToken string }
		if err := r.call(3, "getAuthStatus", map[string]bool{"includeToken": true, "refreshToken": false}, &auth); err != nil {
			return err
		}
		if auth.AuthMethod != "chatgpt" || auth.AuthToken == "" {
			return errors.New("managed ChatGPT token unavailable")
		}
		tokens = authTokens{auth.AuthToken, id.workspace, user.Account.PlanType}
		return nil
	})
	return tokens, err
}

// Authentication is server-wide. Never switch another loaded conversation
// (including a background agent) along with the foreground thread.
func (b *backend) onlyThread(ctx context.Context, thread string, notify func([]byte) error) bool {
	data, err := b.exchange(ctx, packet("cx-loaded", "thread/loaded/list", map[string]int{"limit": 2}), notify)
	var list struct {
		Data       []string
		NextCursor *string
	}
	return err == nil && json.Unmarshal(data, &list) == nil && list.NextCursor == nil && len(list.Data) == 1 && list.Data[0] == thread
}

// Before login, unsupported servers can keep running unchanged. Once login
// has been sent, a timeout or mismatch needs a replacement server.
func (b *backend) switchLogin(ctx context.Context, s *state, row account, thread string, notify func([]byte) error) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if !b.onlyThread(ctx, thread, notify) {
		return false, nil
	}
	id := liveIdentity{loginHash: row.LoginHash}
	tokens, err := s.credentials(ctx, row.Name, id, false)
	if err != nil {
		return false, nil
	}
	id.workspace = tokens.AccountID
	params := struct {
		Type string `json:"type"`
		authTokens
	}{"chatgptAuthTokens", tokens}
	data, err := b.exchange(ctx, packet("cx-login", "account/login/start", params), notify)
	var login struct{ Type string }
	if err != nil || json.Unmarshal(data, &login) != nil || login.Type != params.Type {
		return false, errLoginUnknown
	}
	data, err = b.exchange(ctx, packet("cx-account", "account/read", map[string]bool{"refreshToken": false}), notify)
	var user accountDetails
	if err != nil || json.Unmarshal(data, &user) != nil || user.identity() != id || !b.onlyThread(ctx, thread, notify) {
		return false, errLoginUnknown
	}
	b.external = &id
	return true, nil
}

// The server still runs in its original CODEX_HOME. A terminal login or
// logout here could change that profile instead of the live account.
func changesLogin(method string) bool {
	switch method {
	case "account/login/start", "account/logout", "accountSession/add", "accountSession/switch":
		return true
	}
	return false
}

func (b *backend) refreshLogin(ctx context.Context, active string, request message) error {
	var params struct{ PreviousAccountID string }
	s, err := load()
	if err == nil && s.index(active) >= 0 && json.Unmarshal(request.Params, &params) == nil &&
		(params.PreviousAccountID == "" || params.PreviousAccountID == b.external.workspace) {
		if tokens, err := s.credentials(ctx, active, *b.external, true); err == nil {
			reply, _ := json.Marshal(map[string]any{"id": request.ID, "result": tokens})
			return b.send(reply)
		}
	}
	reply, _ := json.Marshal(map[string]any{"id": request.ID, "error": map[string]any{"code": -32603, "message": "cx: could not refresh the active profile"}})
	return b.send(reply)
}
