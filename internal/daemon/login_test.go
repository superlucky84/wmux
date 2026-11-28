package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/superlucky84/wmux/internal/controller"
	"github.com/superlucky84/wmux/internal/providers"
)

type loginStub struct{ state providers.LoginState }

func (s loginStub) Submit(context.Context, providers.SubmitRequest) (providers.SubmitResult, error) {
	return providers.SubmitResult{Outcome: providers.NotSent}, nil
}
func (s loginStub) Ready(context.Context, providers.Target) (bool, string, error) {
	return false, "", nil
}
func (s loginStub) Login(context.Context) (providers.LoginState, string) { return s.state, "stub" }

func TestInvitesAreRefusedOnlyForAProviderThatIsNotLoggedIn(t *testing.T) {
	h := &handler{d: &Daemon{Adapters: map[string]controller.Adapter{
		"codex": loginStub{providers.NotLoggedIn}, "claude": loginStub{providers.LoggedIn}, "antigravity": loginStub{providers.LoginUnknown}}}}
	var coded codedError
	if err := h.requireLogin(context.Background(), "codex"); !errors.As(err, &coded) || coded.Code() != "logged_out" {
		t.Fatalf("not logged in: %v", err)
	}
	for _, provider := range []string{"claude", "antigravity", "fake"} {
		if err := h.requireLogin(context.Background(), provider); err != nil {
			t.Errorf("%s refused: %v", provider, err)
		}
	}
}
