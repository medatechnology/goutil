package medaerror

import (
	"errors"
	"fmt"
	"testing"
)

type causeError struct{}

func (*causeError) Error() string { return "cause" }
func TestErrorChain(t *testing.T) {
	cause := &causeError{}
	e := New(42, "internal", "safe response", nil)
	e.Err = fmt.Errorf("wrapped: %w", cause)
	if !errors.Is(e, cause) {
		t.Fatal("underlying error lost")
	}
	var target *causeError
	if !errors.As(fmt.Errorf("outer: %w", e), &target) || target != cause {
		t.Fatal("typed cause lost")
	}
	if e.Response() != "safe response" || e.Error() != "internal" {
		t.Fatal("existing error contract changed")
	}
	if NewString("plain").Unwrap() != nil {
		t.Fatal("nil cause changed")
	}
}
