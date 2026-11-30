//go:build !darwin

package applevm

import (
	"context"
	"errors"
	"testing"

	"github.com/linkxzhou/SimpleBase/gosandbox/vm"
)

func TestNewUnavailable(t *testing.T) {
	d, err := New(context.Background(), Options{})
	if d != nil || !errors.Is(err, vm.ErrUnavailable) {
		t.Fatalf("driver=%v err=%v", d, err)
	}
}
