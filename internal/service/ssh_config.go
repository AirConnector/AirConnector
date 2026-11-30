package service

import (
	"strconv"
	"strings"
)

type SSHConfigHost struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
}

// ParseSSHConfig extracts Host blocks with HostName, Port and User. Wildcard
// blocks are skipped, as are directives unrelated to the import preview.
func ParseSSHConfig(content string) []SSHConfigHost {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var result []SSHConfigHost
	var current *SSHConfigHost

	flush := func() {
		if current == nil || current.Name == "" {
			return
		}
		if current.Host == "" {
			current.Host = current.Name
		}
		if current.Port == 0 {
			current.Port = 22
		}
		result = append(result, *current)
		current = nil
	}

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value := splitSSHConfigLine(line)
		if key == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "host":
			flush()
			aliases := strings.Fields(value)
			if len(aliases) == 0 {
				current = nil
				continue
			}
			wildcard := false
			for _, alias := range aliases {
				if strings.ContainsAny(alias, "*?") {
					wildcard = true
					break
				}
			}
			if wildcard {
				current = nil
				continue
			}
			current = &SSHConfigHost{Name: aliases[0], Port: 22}
		case "hostname":
			if current != nil {
				current.Host = unquoteSSHValue(value)
			}
		case "port":
			if current != nil {
				if port, err := strconv.Atoi(unquoteSSHValue(value)); err == nil && port > 0 && port <= 65535 {
					current.Port = port
				}
			}
		case "user":
			if current != nil {
				current.Username = unquoteSSHValue(value)
			}
		}
	}
	flush()

	seen := make(map[string]struct{}, len(result))
	deduped := make([]SSHConfigHost, 0, len(result))
	for _, host := range result {
		key := host.Name + "\x00" + host.Host + "\x00" + strconv.Itoa(host.Port)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		deduped = append(deduped, host)
	}
	return deduped
}

func splitSSHConfigLine(line string) (string, string) {
	if idx := strings.Index(line, "="); idx > 0 {
		key := strings.TrimSpace(line[:idx])
		if !strings.ContainsAny(key, " \t") {
			return key, strings.TrimSpace(line[idx+1:])
		}
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return fields[0], ""
	}
	return fields[0], strings.TrimSpace(line[len(fields[0]):])
}

func unquoteSSHValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
	}
	return strings.TrimSpace(value)
}
