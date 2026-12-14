package main

import "testing"

func TestEnvInt(t *testing.T) {
	for _, c := range []struct {
		value string
		want  int
	}{{"", 0}, {"3", 3}, {"100", 100}, {"abc", -1}, {"1.5", -1}, {"-4", -4}} {
		t.Setenv("CV_TEST_INT", c.value)
		if got := envInt("CV_TEST_INT"); got != c.want {
			t.Errorf("%q: got %d, want %d", c.value, got, c.want)
		}
	}
}
