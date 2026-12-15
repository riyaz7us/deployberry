package files

import "github.com/gin-gonic/gin"

func RegisterRoutes(r *gin.RouterGroup) {
	filemanager := r.Group("/filemanager")
	files := r.Group("/files")
	git := r.Group("/git")
	{
		// File Manager routes
		files.GET("", ListFiles)
		files.POST("/upload", uploadFile)
		files.POST("/delete", DeleteFile)
		files.POST("/mkdir", CreateDirectory)
		files.POST("/rename", RenameFile)
		filemanager.POST("/download", downloadFile)
		filemanager.POST("/read", ReadFile)
		filemanager.POST("/write", WriteFile)

		// Git Management routes
		git.POST("/operation", executeGitOperation)
		git.GET("/status", getGitStatus)
		git.GET("/ssh-key", getSSHKey)
	}
}
