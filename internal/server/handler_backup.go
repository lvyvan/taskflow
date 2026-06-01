package server

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"taskflow/internal/config"
)

// handleBackupExport 响应 GET /api/backup/export，将数据库导出为紧凑的 SQLite 文件。
// 使用 VACUUM INTO 生成独立的、无 WAL/SHM 依赖的数据库文件。
// 若 VACUUM INTO 不可用，回退为直接拷贝数据库文件。
func (s *Server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	tmpPath := filepath.Join(os.TempDir(), "taskflow_backup.db")
	defer os.Remove(tmpPath)

	// 尝试 VACUUM INTO（SQLite 3.27+）
	// 转义路径中的单引号防止 SQL 解析错误
	safePath := strings.ReplaceAll(tmpPath, "'", "''")
	_, err := s.store.DB().Exec(fmt.Sprintf("VACUUM INTO '%s'", safePath))
	if err != nil {
		// 回退：直接拷贝文件
		if copyErr := copyFile(config.DBPath(), tmpPath); copyErr != nil {
			s.writeJSON(w, 500, apiError(500, fmt.Sprintf("备份失败: %v", copyErr)))
			return
		}
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=taskflow_backup.db")

	f, err := os.Open(tmpPath)
	if err != nil {
		s.writeJSON(w, 500, apiError(500, fmt.Sprintf("读取备份文件失败: %v", err)))
		return
	}
	defer f.Close()

	stat, _ := f.Stat()
	if stat != nil {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", stat.Size()))
	}

	if _, err := io.Copy(w, f); err != nil {
		slog.Warn("备份传输中断", "error", err)
	}
}

// copyFile 将 src 文件完整拷贝到 dst。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
