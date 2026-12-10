package jobs

import (
	"errors"
	"strings"
	"testing"
)

func TestOutcome(t *testing.T) {
	boom := errors.New("boom")

	tests := []struct {
		name       string
		res        Result
		err        error
		wantStatus string
		wantMsg    string
		wantSubstr string
	}{
		{name: "clean run is ok", res: Result{ItemsSeen: 3, ItemsCreated: 3}, wantStatus: StatusOK},
		{name: "run error is failed", res: Result{}, err: boom, wantStatus: StatusFailed, wantMsg: "boom"},
		{name: "run error wins over failed items", res: Result{ItemsFailed: 2}, err: boom, wantStatus: StatusFailed, wantMsg: "boom"},
		{name: "partial message is partial", res: Result{Partial: "2 pages failed"}, wantStatus: StatusPartial, wantMsg: "2 pages failed"},
		{name: "failed items without message are partial", res: Result{ItemsSeen: 3, ItemsFailed: 2}, wantStatus: StatusPartial, wantSubstr: "2"},
		{
			name:       "item errors without message are partial",
			res:        Result{Errors: []ItemError{{ItemRef: "a", Message: "x"}}},
			wantStatus: StatusPartial, wantSubstr: "1",
		},
		{name: "explicit message kept when items failed", res: Result{ItemsFailed: 1, Partial: "custom"}, wantStatus: StatusPartial, wantMsg: "custom"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, msg := outcome(tc.res, tc.err)
			if status != tc.wantStatus {
				t.Errorf("status = %q, want %q", status, tc.wantStatus)
			}
			if tc.wantMsg != "" && msg != tc.wantMsg {
				t.Errorf("msg = %q, want %q", msg, tc.wantMsg)
			}
			if tc.wantSubstr != "" && !strings.Contains(msg, tc.wantSubstr) {
				t.Errorf("msg = %q, want it to contain %q", msg, tc.wantSubstr)
			}
			if tc.wantStatus == StatusOK && msg != "" {
				t.Errorf("ok run has message %q", msg)
			}
		})
	}
}
