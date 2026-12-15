package containerapps

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"

	"github.com/gin-gonic/gin"
)

// Operations that change an app's containers or data must not overlap: an update in the middle of a
// backup would store half of each version.

var (
	appLocksMu sync.Mutex
	appLocks   = make(map[uint]string) // what is being done, by application ID
)

// BusyError means that something else is being done with the app.
type BusyError struct{ Operation string }

func (e *BusyError) Error() string {
	return fmt.Sprintf("Another operation is running on this application: %s. Try again when it is done.", e.Operation)
}

// LockApp reserves an app for an operation, or returns a BusyError.
func LockApp(id uint, operation string) (unlock func(), err error) {
	appLocksMu.Lock()
	defer appLocksMu.Unlock()
	if current, busy := appLocks[id]; busy {
		return nil, &BusyError{current}
	}
	appLocks[id] = operation
	return func() {
		appLocksMu.Lock()
		defer appLocksMu.Unlock()
		delete(appLocks, id)
	}, nil
}

// WaitLockApp reserves an app as soon as it is free.
func WaitLockApp(ctx context.Context, id uint, operation string) (unlock func(), err error) {
	for {
		if unlock, err = LockApp(id, operation); err == nil {
			return unlock, nil
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Second):
		}
	}
}

// lockForRequest reserves an app for a request, or responds with a conflict.
func lockForRequest(c *gin.Context, id uint, operation string) (unlock func(), ok bool) {
	unlock, err := LockApp(id, operation)
	if err != nil {
		errs.Respond(c, http.StatusConflict, err)
		return nil, false
	}
	return unlock, true
}
