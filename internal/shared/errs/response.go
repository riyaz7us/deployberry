package errs

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Respond sends a failed request's answer:
//
//	{"success": false, "error": "<top-level message>", "details": {"cause": "<whole chain>", "stack": [...]}}
//
// The UI shows error. details is there for developers. It is left out when it would only repeat
// error. Fields in extra, such as the steps of an installation, are added. Errors with a status
// of 500 or more are also logged, with their stack.
func Respond(c *gin.Context, status int, err error, extra ...gin.H) {
	body := gin.H{"success": false, "error": Message(err)}
	details := gin.H{}
	if full := err.Error(); full != body["error"] {
		details["cause"] = full
	}
	stack := Stack(err)
	if stack != nil {
		details["stack"] = stack
	}
	if len(details) > 0 {
		body["details"] = details
	}
	for _, fields := range extra {
		for k, v := range fields {
			body[k] = v
		}
	}
	if status >= http.StatusInternalServerError {
		log.Printf("[api] %s %s: %v%s", c.Request.Method, c.FullPath(), err, formatStack(stack))
	}
	c.JSON(status, body)
}

// RespondPublic is Respond for requests that are answered before a login, such as the login itself:
// the cause and the stack stay in the log, where only the server's administrator sees them.
func RespondPublic(c *gin.Context, status int, err error) {
	Log("[api] "+c.Request.Method+" "+c.FullPath()+":", err)
	c.JSON(status, gin.H{"success": false, "error": Message(err)})
}

// Fail sends a failed request's answer with a message only, for requests that the client got wrong.
func Fail(c *gin.Context, status int, message string, extra ...gin.H) {
	body := gin.H{"success": false, "error": message}
	for _, fields := range extra {
		for k, v := range fields {
			body[k] = v
		}
	}
	c.JSON(status, body)
}

// Log writes err with its stack to the log, for errors that no request answers, such as those of
// background jobs.
func Log(prefix string, err error) {
	log.Printf("%s %v%s", prefix, err, formatStack(Stack(err)))
}

func formatStack(stack []string) string {
	s := ""
	for _, frame := range stack {
		s += "\n\tat " + frame
	}
	return s
}
