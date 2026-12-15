package errs

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func createRecord() error {
	return Wrap(errors.New("UNIQUE constraint failed"), "Failed to create the backup record")
}

func TestWrap(t *testing.T) {
	if Wrap(nil, "x") != nil || Wrapf(nil, "x %d", 1) != nil {
		t.Fatal("wrapping nil must return nil")
	}
	err := createRecord()
	if got := err.Error(); got != "Failed to create the backup record: UNIQUE constraint failed" {
		t.Errorf("Error() = %q", got)
	}
	if got := Message(err); got != "Failed to create the backup record" {
		t.Errorf("Message() = %q", got)
	}
	stack := Stack(err)
	if len(stack) == 0 || !strings.HasPrefix(stack[0], "shared/errs.createRecord (errs_test.go:") {
		t.Errorf("Stack() = %q", stack)
	}
}

func TestOuterMessages(t *testing.T) {
	inner := createRecord()
	innerStack := Stack(inner)

	// An outer Wrap replaces the top-level message and keeps the stack of the inner one
	outer := Wrap(inner, "Failed to back up the app")
	if got := Message(outer); got != "Failed to back up the app" {
		t.Errorf("Message() = %q", got)
	}
	if got := Stack(outer); fmt.Sprint(got) != fmt.Sprint(innerStack) {
		t.Errorf("Stack() = %q, want the inner stack %q", got, innerStack)
	}

	// fmt.Errorf around an Error keeps its text in the message
	formatted := fmt.Errorf("shop: %w", inner)
	if got := Message(formatted); got != "shop: Failed to create the backup record" {
		t.Errorf("Message() = %q", got)
	}

	// Errors without an Error are returned whole
	plain := fmt.Errorf("not enough disk space: %w", errors.New("1 MB free"))
	if got := Message(plain); got != plain.Error() || Stack(plain) != nil {
		t.Errorf("Message() = %q, Stack() = %q", got, Stack(plain))
	}

	// The stack is found through errors.Join
	if Stack(errors.Join(inner, errors.New("other"))) == nil {
		t.Error("no stack through errors.Join")
	}
}

func TestRespond(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/backups", nil)
	Respond(c, http.StatusInternalServerError, createRecord(), gin.H{"steps": []string{"one"}})

	var body struct {
		Success bool     `json:"success"`
		Error   string   `json:"error"`
		Steps   []string `json:"steps"`
		Details struct {
			Cause string   `json:"cause"`
			Stack []string `json:"stack"`
		} `json:"details"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusInternalServerError || body.Success || body.Error != "Failed to create the backup record" ||
		!strings.HasSuffix(body.Details.Cause, "UNIQUE constraint failed") || len(body.Details.Stack) == 0 || len(body.Steps) != 1 {
		t.Errorf("response %d: %s", w.Code, w.Body)
	}

	// A plain message has no details
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	Fail(c, http.StatusBadRequest, "Invalid application ID")
	if strings.Contains(w.Body.String(), "details") {
		t.Errorf("response: %s", w.Body)
	}

	// Without a login, only the message is sent
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/login", nil)
	RespondPublic(c, http.StatusInternalServerError, createRecord())
	if body := w.Body.String(); strings.Contains(body, "details") || strings.Contains(body, "UNIQUE") {
		t.Errorf("response: %s", body)
	}
}
