package skill_client_test

import "github.com/gin-gonic/gin"

// In productie draait gin in release mode (compacte JSON); de tests ook.
func init() { gin.SetMode(gin.TestMode) }
