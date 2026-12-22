package server

import (
	"net/http"
	"os"
	"strings"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	Username string `json:"username"`
	Role     string `json:"role,omitempty"` // agentRole for an orchestrator's token
	jwt.RegisteredClaims
}

func authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Skip middleware for login route
		if c.Request.URL.Path == "/api/login" || c.Request.URL.Path == "/login" {
			c.Next()
			return
		}

		if fromPanel(c.Request) {
			c.Set("username", "orchestrator")
			c.Next()
			return
		}

		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			errs.Fail(c, http.StatusUnauthorized, "Authorization header is required")
			c.Abort()
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			errs.Fail(c, http.StatusUnauthorized, "Invalid authorization header format")
			c.Abort()
			return
		}

		tokenString := parts[1]
		claims := &Claims{}

		jwtSecret := []byte(os.Getenv("JWT_SECRET"))
		if len(jwtSecret) == 0 {
			db := repository.GetDB()
			var jwtConfig repository.Config
			if err := db.Where("key = ?", "jwt_secret").First(&jwtConfig).Error; err == nil && jwtConfig.Value != "" {
				jwtSecret = []byte(jwtConfig.Value)
				os.Setenv("JWT_SECRET", jwtConfig.Value)
			}
		}

		if len(jwtSecret) == 0 {
			errs.RespondPublic(c, http.StatusInternalServerError, errs.New("Authentication secret is not configured"))
			c.Abort()
			return
		}

		token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
			return jwtSecret, nil
		})

		if err != nil || !token.Valid {
			errs.Fail(c, http.StatusUnauthorized, "Invalid token")
			c.Abort()
			return
		}

		if claims.Role == agentRole {
			old, err := revoked(claims.IssuedAt)
			if err != nil {
				errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to check the agent token"))
				c.Abort()
				return
			}
			if old {
				errs.Fail(c, http.StatusUnauthorized, "This agent token has been revoked")
				c.Abort()
				return
			}
			addresses, err := whitelist()
			if err != nil {
				errs.Respond(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to read the IP whitelist"))
				c.Abort()
				return
			}
			if ip := clientIP(c.Request); !allowed(ip, addresses) {
				errs.Fail(c, http.StatusForbidden, "The agent token is not accepted from "+ip.String()+": it is limited to the whitelisted IP")
				c.Abort()
				return
			}
		}

		c.Set("username", claims.Username)
		c.Next()
	}
}
