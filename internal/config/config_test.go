package config

import "testing"

func TestNormalizeAudits(t *testing.T) {
	if got, err := NormalizeAudits(nil); err != nil || got != nil {
		t.Errorf("empty list = %v, %v; want nil, nil", got, err)
	}
	got, err := NormalizeAudits([]string{" Docker ", "GO"})
	if err != nil || len(got) != 2 || got[0] != "docker" || got[1] != "go" {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := NormalizeAudits([]string{"terraform"}); err == nil {
		t.Errorf("unknown audit must be rejected")
	}
	if got, err := NormalizeAudits([]string{"", "npm"}); err != nil || len(got) != 1 {
		t.Errorf("blank entries must be dropped, got %v %v", got, err)
	}
}
