package tutor

import (
	"strings"
	"testing"
)

func TestLevelRule(t *testing.T) {
	s := New(nil, nil, Options{}).NewSession()
	if s.levelRule() != "" {
		t.Fatalf("no level chosen should add nothing, got %q", s.levelRule())
	}
	if err := s.SetLevel("beginner"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.levelRule(), "beginner (A1-A2)") {
		t.Fatalf("beginner rule: %q", s.levelRule())
	}
	if err := s.SetLevel("expert"); err == nil {
		t.Fatal("an unknown level should be refused")
	}
	if s.Level() != "beginner" {
		t.Fatalf("a refused level must not replace the current one, got %q", s.Level())
	}
	if err := s.SetLevel(""); err != nil || s.levelRule() != "" {
		t.Fatalf("back to the profile: %v %q", err, s.levelRule())
	}
}
