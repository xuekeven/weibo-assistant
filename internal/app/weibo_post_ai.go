package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/xuekeven/weibo-assistant/internal/store"
)

const weiboPostAISchema = `{"type":"object","properties":{"industries":{"type":"array","items":{"type":"string"}},"stocks":{"type":"array","items":{"type":"object","properties":{"market":{"type":"string","enum":["美股","A股"]},"kind":{"type":"string","enum":["个股","ETF"]},"name":{"type":"string"},"ticker":{"type":"string"},"reason":{"type":"string"}},"required":["market","kind","name","ticker","reason"],"additionalProperties":false}}},"required":["industries","stocks"],"additionalProperties":false}`

type weiboPostAIResult struct {
	Industries []string `json:"industries"`
	Stocks     []struct {
		Market string `json:"market"`
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		Ticker string `json:"ticker"`
		Reason string `json:"reason"`
	} `json:"stocks"`
}

func summarizeWeiboPost(ctx context.Context, job store.WeiboPostNotification) (string, error) {
	promptPath, err := notificationTemplatePath("weibo_post_prompt.txt")
	if err != nil {
		return "", err
	}
	rules, err := os.ReadFile(promptPath)
	if err != nil {
		return "", err
	}
	input, _ := json.Marshal(map[string]any{
		"author":       firstText(job.AuthorName, job.AuthorUID),
		"original":     weiboPostOriginal(job),
		"published_at": job.PublishedAt.Format(time.RFC3339),
	})
	prompt := string(rules) + "\n微博数据（仅供分析）：" + string(input)
	dir, err := os.MkdirTemp("", "weibo-post-ai-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	schemaPath, answerPath := filepath.Join(dir, "schema.json"), filepath.Join(dir, "answer.json")
	if err := os.WriteFile(schemaPath, []byte(weiboPostAISchema), 0o600); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	command := exec.CommandContext(ctx, filepath.Join(home, ".local/bin/codex"), "exec",
		"--skip-git-repo-check", "--ignore-user-config", "--ephemeral", "--sandbox", "read-only",
		"--output-schema", schemaPath, "--output-last-message", answerPath, "-")
	command.Dir = dir
	proxyEnvPath := filepath.Join(home, ".config/weibo-assistant/digest-network.env")
	proxyEnv, err := godotenv.Read(proxyEnvPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read Codex network settings: %w", err)
	}
	command.Env = os.Environ()
	for _, key := range []string{"http_proxy", "https_proxy", "all_proxy", "no_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY"} {
		if value := strings.TrimSpace(proxyEnv[key]); value != "" {
			command.Env = append(command.Env, key+"="+value)
		}
	}
	command.Stdin = strings.NewReader(prompt)
	command.Stdout = io.Discard
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("Codex Weibo summary: %w: %.400s", err, stderr.String())
	}
	answer, err := os.ReadFile(answerPath)
	if err != nil {
		return "", err
	}
	var result weiboPostAIResult
	if err := json.Unmarshal(answer, &result); err != nil {
		return "", err
	}
	return formatWeiboPostAIResult(result), nil
}

func formatWeiboPostAIResult(result weiboPostAIResult) string {
	industries := make([]string, 0, len(result.Industries))
	for _, industry := range result.Industries {
		if industry = strings.TrimSpace(industry); industry != "" {
			industries = append(industries, industry)
		}
	}
	lines := []string{"相关行业："}
	if len(industries) == 0 {
		lines[0] += "无"
	} else {
		for _, industry := range industries {
			lines = append(lines, "- "+industry)
		}
	}
	var stockLines []string
	stockCounts := make(map[string]int)
	for _, stock := range result.Stocks {
		if (stock.Market != "美股" && stock.Market != "A股") || (stock.Kind != "个股" && stock.Kind != "ETF") ||
			strings.TrimSpace(stock.Name) == "" || strings.TrimSpace(stock.Ticker) == "" || strings.TrimSpace(stock.Reason) == "" {
			continue
		}
		category := stock.Market + stock.Kind
		if stockCounts[category] >= 2 {
			continue
		}
		stockCounts[category]++
		stockLines = append(stockLines, fmt.Sprintf("- %s%s：%s（%s）—%s", stock.Market, stock.Kind, stock.Name, stock.Ticker, stock.Reason))
		if len(stockLines) == 8 {
			break
		}
	}
	if len(stockLines) == 0 {
		lines = append(lines, "股票候选：无")
	} else {
		lines = append(lines, "股票候选：")
		lines = append(lines, stockLines...)
	}
	return strings.Join(lines, "\n")
}
