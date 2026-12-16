package auth

import "testing"

func TestHandoff(t *testing.T) {
	v := NewVerifier("secret")
	verifier, challenge := NewPKCE()
	code := v.IssueHandoff(Actor{UserID: "u1", Provider: "github"}, challenge)

	if a, err := v.RedeemHandoff(code, verifier); err != nil || a.UserID != "u1" || a.Provider != "github" {
		t.Fatalf("valid handoff: %+v %v", a, err)
	}
	other, _ := NewPKCE()
	if _, err := v.RedeemHandoff(code, other); err == nil {
		t.Error("redeemed with someone else's verifier")
	}
	if _, err := v.RedeemHandoff(code, ""); err == nil {
		t.Error("redeemed without a verifier")
	}
	if _, err := NewVerifier("other").RedeemHandoff(code, verifier); err == nil {
		t.Error("redeemed with another secret")
	}
	if _, err := v.Verify(code); err == nil {
		t.Error("a handoff code works as a session token")
	}
	if _, err := v.RedeemHandoff(v.Issue(Actor{UserID: "u1"}), verifier); err == nil {
		t.Error("a session token works as a handoff code")
	}
}
