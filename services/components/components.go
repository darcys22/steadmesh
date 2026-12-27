package components

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type Role string

const (
	Core       Role = "core"
	Board      Role = "board"
	Tasks      Role = "tasks"
	Memory     Role = "memory"
	Messages   Role = "messages"
	Delegation Role = "delegation"
	Slack      Role = "slack"
	HumanChat  Role = "human-chat"
)

func ParseRole(value string) (Role, error) {
	if value == "" {
		return Core, nil
	}
	role := Role(value)
	switch role {
	case Core, Board, Tasks, Memory, Messages, Delegation, Slack, HumanChat:
		return role, nil
	default:
		return "", fmt.Errorf("unknown component %q", value)
	}
}

func (r Role) IsCore() bool { return r == "" || r == Core }

func (r Role) Adapter() string {
	switch r {
	case Slack:
		return "slack"
	case HumanChat:
		return "terminal"
	default:
		return ""
	}
}

func ToolRole(name string) Role {
	prefix, _, _ := strings.Cut(name, ".")
	switch prefix {
	case "board":
		return Board
	case "work":
		return Tasks
	case "memory":
		return Memory
	case "messages":
		return Messages
	case "tasks", "teams", "branches":
		return Delegation
	default:
		return Core
	}
}

func (r Role) AllowsTool(name string) bool {
	return r.IsCore() || (r.Adapter() == "" && ToolRole(name) == r)
}

func AdapterRole(adapter string) Role {
	switch adapter {
	case "slack":
		return Slack
	case "terminal":
		return HumanChat
	default:
		return Core
	}
}

type Routes map[Role]*url.URL

func ParseRoutes(raw string) (Routes, error) {
	routes := Routes{}
	if raw == "" {
		return routes, nil
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("component URLs must be a JSON object: %w", err)
	}
	for name, value := range values {
		role, err := ParseRole(name)
		if err != nil || role.IsCore() {
			return nil, fmt.Errorf("invalid remote component %q", name)
		}
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
			u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
			return nil, fmt.Errorf("component %q requires a base HTTP(S) URL with no credentials, path, query or fragment", name)
		}
		u.Path = ""
		routes[role] = u
	}
	return routes, nil
}
