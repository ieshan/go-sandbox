// Package errutil provides sandbox-specific error helpers using erm.
package errutil

import (
	"errors"
	"net/http"
	"testing"

	"github.com/c3p0-box/utils/erm"
)

func TestPathNotFound(t *testing.T) {
	err := PathNotFound("read", "/test/file.txt", errors.New("not found"))
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusNotFound {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusNotFound)
	}
}

func TestPathAlreadyExists(t *testing.T) {
	err := PathAlreadyExists("mkdir", "/test/dir", errors.New("exists"))
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusConflict {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusConflict)
	}
}

func TestPathPermissionDenied(t *testing.T) {
	err := PathPermissionDenied("read", "/test/secret.txt", errors.New("permission denied"))
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusForbidden {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusForbidden)
	}
}

func TestPathEscape(t *testing.T) {
	err := PathEscape("validate", "../../../etc/passwd")
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusBadRequest)
	}
}

func TestInvalidPath(t *testing.T) {
	err := InvalidPath("validate", "test\x00file", "null byte in path", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusBadRequest)
	}
}

func TestSandboxClosed(t *testing.T) {
	err := SandboxClosed("read")
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusBadRequest)
	}
}

func TestExecFailed(t *testing.T) {
	err := ExecFailed("execute", "command failed", errors.New("exit status 1"))
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusInternalServerError)
	}
}

func TestExecTimeout(t *testing.T) {
	err := ExecTimeout("execute", errors.New("context deadline exceeded"))
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusRequestTimeout {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusRequestTimeout)
	}
}

func TestInvalidCommand(t *testing.T) {
	err := InvalidCommand("execute", "empty command")
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusBadRequest)
	}
}

func TestCommandBlocked(t *testing.T) {
	err := CommandBlocked("execute", "eval")
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusForbidden {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusForbidden)
	}
}

func TestCommandForbidden(t *testing.T) {
	err := CommandForbidden("execute", "rm")
	if err == nil {
		t.Fatal("expected error")
	}
	if erm.Status(err) != http.StatusForbidden {
		t.Errorf("status = %d, want %d", erm.Status(err), http.StatusForbidden)
	}
}
