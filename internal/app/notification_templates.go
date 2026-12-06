package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

type notificationTemplateData struct {
	Sender      string
	SentAt      string
	Content     string
	Author      string
	PublishedAt string
	Original    string
	AISummary   string
	URL         string
}

// Read on each new notification so edits under template/ take effect without a restart.
func renderNotificationTemplate(name string, data notificationTemplateData) (string, error) {
	path, err := notificationTemplatePath(name)
	if err != nil {
		return "", err
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	tmpl, err := template.New(name).Option("missingkey=error").Parse(string(source))
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", path, err)
	}
	var output bytes.Buffer
	if err := tmpl.Execute(&output, data); err != nil {
		return "", fmt.Errorf("execute %s: %w", path, err)
	}
	return strings.TrimRight(output.String(), "\r\n"), nil
}

func notificationTemplatePath(name string) (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(directory, "template", name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	return "", fmt.Errorf("notification template %q not found under current working directory or its parents", name)
}
