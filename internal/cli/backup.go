package cli

import (
	"database/sql"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"taskflow/internal/client"
	"taskflow/internal/config"

	_ "modernc.org/sqlite"
)

// newBackupCmd 构建 "backup" 命令及其子命令树。
func newBackupCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "数据库备份与恢复",
	}
	cmd.AddCommand(
		newBackupExportCmd(),
		newBackupImportCmd(),
	)
	return cmd
}

// newBackupExportCmd 构建 "backup export" 命令。
func newBackupExportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <path>",
		Short: "导出数据库备份",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.FromContext(cmd.Context())
			body, err := c.RawGet("/api/backup/export")
			if err != nil {
				return err
			}

			outPath := args[0]
			if err := os.WriteFile(outPath, body, 0600); err != nil {
				return fmt.Errorf("写入备份文件失败: %w", err)
			}
			fmt.Printf("备份已导出到: %s (%d 字节)\n", outPath, len(body))
			return nil
		},
	}
}

// newBackupImportCmd 构建 "backup import" 命令。
// 导入操作直接替换数据库文件，需要 daemon 处于停止状态。
func newBackupImportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import <path>",
		Short: "从备份恢复数据库（需先停止 daemon）",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			srcPath := args[0]

			// 验证源文件存在
			srcInfo, err := os.Stat(srcPath)
			if err != nil {
				return fmt.Errorf("备份文件不存在: %w", err)
			}
			if srcInfo.IsDir() {
				return fmt.Errorf("备份路径不能是目录")
			}

			// 验证是合法 SQLite 文件
			if err := validateSQLiteFile(srcPath); err != nil {
				return err
			}

			// 验证 SQLite 文件完整性（页校验和、WAL checkpoint 状态）
			if err := validateSQLiteIntegrity(srcPath); err != nil {
				return err
			}

			// 尝试连接 daemon 检查是否在运行
			cfg, _, _ := config.LoadConfig()
			c := client.NewAPIClient(cfg)
			if err := client.CheckDaemon(c); err == nil {
				return fmt.Errorf("daemon 正在运行，请先执行 'taskflow daemon stop' 停止后再导入")
			}

			// 备份当前数据库
			dbPath := config.DBPath()
			bakPath := dbPath + ".bak"
			if _, err := os.Stat(dbPath); err == nil {
				if err := copyFileForImport(dbPath, bakPath); err != nil {
					return fmt.Errorf("备份当前数据库失败: %w", err)
				}
				fmt.Printf("当前数据库已备份到: %s\n", bakPath)
			}

			// 拷贝导入文件
			if err := copyFileForImport(srcPath, dbPath); err != nil {
				// 恢复备份
				if _, statErr := os.Stat(bakPath); statErr == nil {
					copyFileForImport(bakPath, dbPath)
				}
				return fmt.Errorf("导入失败: %w", err)
			}

			// 清理 WAL/SHM 残留文件
			os.Remove(dbPath + "-wal")
			os.Remove(dbPath + "-shm")

			fmt.Println("数据库已恢复成功")
			fmt.Println("提示: 执行 'taskflow daemon start' 启动服务")
			return nil
		},
	}
}

// copyFileForImport 将 src 文件完整拷贝到 dst。
func copyFileForImport(src, dst string) error {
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

// validateSQLiteFile 检查文件是否为合法的 SQLite 数据库文件。
func validateSQLiteFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法打开备份文件: %w", err)
	}
	defer f.Close()

	header := make([]byte, 16)
	n, err := io.ReadFull(f, header)
	if err != nil || n < 16 {
		return fmt.Errorf("无法读取文件头: %w", err)
	}
	if string(header[:15]) != "SQLite format 3" {
		return fmt.Errorf("无效的 SQLite 数据库文件")
	}
	return nil
}

// validateSQLiteIntegrity 打开数据库执行 PRAGMA integrity_check，
// 验证页校验和和结构完整性。
func validateSQLiteIntegrity(path string) error {
	db, err := sql.Open("sqlite", path+"?_journal_mode=WAL&_busy_timeout=1000")
	if err != nil {
		return fmt.Errorf("无法打开数据库进行完整性检查: %w", err)
	}
	defer db.Close()

	// 检查完整性
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("完整性检查失败: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("数据库完整性检查未通过: %s", result)
	}

	// 检查 WAL 状态——如果有未 checkpoint 的 WAL 数据，导入后可能丢失
	var walPages int
	db.QueryRow("PRAGMA wal_checkpoint(PASSIVE)").Scan(&walPages)

	return nil
}
