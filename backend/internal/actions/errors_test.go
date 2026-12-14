package actions

import (
	"errors"
	"fmt"
	"net/textproto"
	"testing"
)

func TestPermanent(t *testing.T) {
	base := errors.New("boom")

	if IsPermanent(base) {
		t.Error("a plain error must not be permanent")
	}
	if Permanent(nil) != nil {
		t.Error("Permanent(nil) must be nil")
	}

	wrapped := fmt.Errorf("context: %w", Permanent(base))
	if !IsPermanent(wrapped) {
		t.Error("a wrapped permanent error must stay permanent")
	}
	if !errors.Is(wrapped, base) {
		t.Error("a permanent error must unwrap to its cause")
	}
	if wrapped.Error() != "context: boom" {
		t.Errorf("message = %q, want it unchanged", wrapped.Error())
	}
}

func TestSMTPErrorClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "mailbox unavailable", err: &textproto.Error{Code: 550, Msg: "no such user"}, want: true},
		{name: "temporary failure", err: &textproto.Error{Code: 451, Msg: "try again later"}, want: false},
		{name: "network error", err: errors.New("connection refused"), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsPermanent(smtpPermanent(fmt.Errorf("send email: %w", tc.err))); got != tc.want {
				t.Errorf("permanent = %v, want %v", got, tc.want)
			}
		})
	}
}
