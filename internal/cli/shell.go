package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"taskflow/internal/client"
	"taskflow/internal/config"
)

// runShell 启动交互式 REPL Shell。
// 使用 raw 终端模式支持方向键历史导航和逐字符读取。
// 若终端不支持 raw 模式，自动回退到 runLineShell。
func runShell(c *client.APIClient) error {
	// Load history
	history := loadHistory()
	historyIdx := len(history)

	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		// Fallback to line-based shell
		return runLineShell(c)
	}
	defer term.Restore(fd, oldState)

	fmt.Print("taskflow> ")

	var line []rune
	for {
		b := make([]byte, 1)
		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			break
		}

		ch := b[0]

		switch {
		case ch == 3: // Ctrl+C
			fmt.Print("\r\ntaskflow> ")
			line = nil
		case ch == 4: // Ctrl+D
			fmt.Println("exit")
			saveHistory(history)
			return nil
		case ch == 13 || ch == 10: // Enter
			fmt.Println()
			cmd := strings.TrimSpace(string(line))
			if cmd == "" {
				fmt.Print("taskflow> ")
				line = nil
				continue
			}
			if cmd == "exit" || cmd == "quit" {
				saveHistory(history)
				return nil
			}
			history = append(history, cmd)
			if len(history) > 1000 {
				history = history[1:]
			}
			historyIdx = len(history)

			// Execute command via cobra
			args := append([]string{"taskflow"}, splitArgs(cmd)...)
			shellRoot := buildShellRootCmd(c)
			shellRoot.SetArgs(args[1:])
			if err := shellRoot.Execute(); err != nil {
				fmt.Fprintf(os.Stderr, "错误: %v\n", err)
			}
			fmt.Print("taskflow> ")
			line = nil
		case ch == 27: // Escape sequence (arrow keys)
			os.Stdin.Read(b) // skip [
			os.Stdin.Read(b)
			switch b[0] {
			case 'A': // Up
				if historyIdx > 0 {
					historyIdx--
					line = []rune(history[historyIdx])
					fmt.Print("\r\033[K")
					fmt.Printf("taskflow> %s", string(line))
				}
			case 'B': // Down
				if historyIdx < len(history)-1 {
					historyIdx++
					line = []rune(history[historyIdx])
				} else {
					historyIdx = len(history)
					line = nil
				}
				fmt.Print("\r\033[K")
				fmt.Printf("taskflow> %s", string(line))
			}
		case ch == 127: // Backspace
			if len(line) > 0 {
				line = line[:len(line)-1]
				fmt.Print("\r\033[K")
				fmt.Printf("taskflow> %s", string(line))
			}
		default:
			line = append(line, rune(ch))
			fmt.Print(string(ch))
		}
	}

	saveHistory(history)
	return nil
}

// runLineShell 是 runShell 的回退模式，当终端不支持 raw 模式时使用。
// 基于 bufio.Scanner 逐行读取输入，不支持方向键历史导航。
func runLineShell(c *client.APIClient) error {
	scanner := bufio.NewScanner(os.Stdin)
	history := loadHistory()

	fmt.Print("taskflow> ")
	for scanner.Scan() {
		cmd := strings.TrimSpace(scanner.Text())
		if cmd == "" {
			fmt.Print("taskflow> ")
			continue
		}
		if cmd == "exit" || cmd == "quit" {
			saveHistory(history)
			return nil
		}

		history = append(history, cmd)

		args := append([]string{"taskflow"}, splitArgs(cmd)...)
		shellRoot := buildShellRootCmd(c)
		shellRoot.SetArgs(args[1:])
		if err := shellRoot.Execute(); err != nil {
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		}
		fmt.Print("taskflow> ")
	}

	saveHistory(history)
	return nil
}

// buildShellRootCmd 为交互式 Shell 构建一个临时的 cobra.Command 树。
// 注入已有的 APIClient 到 context 中，跳过 PersistentPreRunE 中的 EnsureDaemon。
func buildShellRootCmd(c *client.APIClient) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "taskflow",
		Hidden: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			// Shell mode: daemon already running, just inject client
			cmd.SetContext(client.WithContext(cmd.Context(), c))
			return nil
		},
	}
	cmd.AddCommand(
		newEventCmd(),
		newStageCmd(),
		newTodayCmd(),
		newInboxCmd(),
		newTagCmd(),
		newLogCmd(),
		newExportCmd(),
		newConfigCmd(),
		newDaemonCmd(),
	)
	cmd.CompletionOptions.HiddenDefaultCmd = true
	return cmd
}

// splitArgs 将命令行字符串按空格分割为参数切片，同时正确处理双引号包围的参数。
func splitArgs(s string) []string {
	var args []string
	var current strings.Builder
	inQuote := false
	for _, ch := range s {
		switch {
		case ch == '"':
			inQuote = !inQuote
		case ch == ' ' && !inQuote:
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}

// loadHistory 从 HistoryPath() 读取命令历史文件。
func loadHistory() []string {
	data, err := os.ReadFile(config.HistoryPath())
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > 1000 {
		lines = lines[len(lines)-1000:]
	}
	return lines
}

// saveHistory 将命令历史写入 HistoryPath() 文件，最多保存 1000 条。
func saveHistory(history []string) {
	if len(history) > 1000 {
		history = history[len(history)-1000:]
	}
	os.MkdirAll(config.ConfigDir(), 0700)
	os.WriteFile(config.HistoryPath(), []byte(strings.Join(history, "\n")), 0600)
}
