package server

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"github.com/riyaz7us/deployberry/internal/shared/repository"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type LoginData struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func loginHandler(c *gin.Context) {
	var login LoginData
	if err := c.ShouldBindJSON(&login); err != nil {
		errs.Fail(c, http.StatusBadRequest, "Invalid input")
		return
	}

	// Get the stored password from auth bucket
	db := repository.GetDB()
	var user repository.User
	err := db.Where("username = ?", login.Username).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			errs.Fail(c, http.StatusUnauthorized, "Invalid username or password")
		} else {
			errs.RespondPublic(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to look up the user"))
		}
		return
	}

	if user.Password == "" {
		errs.Fail(c, http.StatusUnauthorized, "Invalid username or password")
		return
	}

	// Compare the provided password with the stored hash
	err = bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(login.Password))
	if err != nil {
		errs.Fail(c, http.StatusUnauthorized, "Invalid username or password")
		return
	}

	// After successful password verification, generate JWT token
	expirationTime := time.Now().Add(24 * time.Hour)
	claims := &Claims{
		Username: login.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	// Get JWT secret from environment first, then fallback to database
	secretStr := os.Getenv("JWT_SECRET")
	var secretErr error
	if secretStr == "" {
		db = repository.GetDB()
		var jwtSecret repository.Config
		secretErr = db.Where("key = ?", "jwt_secret").First(&jwtSecret).Error
		if secretErr == nil {
			secretStr = jwtSecret.Value
		}
	}

	if secretStr == "" {
		// The cause is the database's error only: the secret itself never goes into the answer
		if secretErr != nil {
			errs.RespondPublic(c, http.StatusInternalServerError, errs.Wrap(secretErr, "Failed to get the JWT secret"))
		} else {
			errs.RespondPublic(c, http.StatusInternalServerError, errs.New("Failed to get the JWT secret"))
		}
		return
	}

	tokenString, err := token.SignedString([]byte(secretStr))
	if err != nil {
		errs.RespondPublic(c, http.StatusInternalServerError, errs.Wrap(err, "Failed to generate the token"))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "loginHandler successful",
		"token":   tokenString,
	})
}

func loggedIn(c *gin.Context) {
	username, exists := c.Get("username")
	if !exists {
		errs.Fail(c, http.StatusUnauthorized, "Not authenticated")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"username": username,
	})
}
