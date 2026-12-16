package tracks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/feature/users"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/auth"
	"github.com/orkhan-huseyn/kukijar/internal/platform/db/dbtest"
)

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Learning Inference Engineering": "learning-inference-engineering",
		"  C++ & Rust!! ":                "c-rust",
		"Учу корейский":                  "",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreate(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	us := users.NewService(pool)
	s := NewService(pool, us)
	a := &auth.Actor{UserID: "00000000-0000-0000-0000-000000000001"}
	if _, err := us.Onboard(ctx, a, users.OnboardInput{Handle: "orkan", DisplayName: "Orkan"}); err != nil {
		t.Fatal(err)
	}

	in := CreateInput{Title: " Learning  Inference ", Description: "Serving LLMs", Topics: []string{"Inference Engineering", "GPUs", "GPUs"}}
	tr, err := s.Create(ctx, a, in)
