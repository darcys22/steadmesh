package components

import "testing"

func TestToolRoleAndRoutes(t *testing.T) {
	for name, want := range map[string]Role{
		"board.search": Board, "work.update": Tasks, "memory.write": Memory,
		"messages.send": Messages, "tasks.start": Delegation, "teams.grow": Delegation,
		"branches.start": Delegation, "connections.invoke": Core, "self": Core,
	} {
		if got := ToolRole(name); got != want {
			t.Errorf("%s: got %s want %s", name, got, want)
		}
		if !want.AllowsTool(name) || !Core.AllowsTool(name) || Slack.AllowsTool(name) || HumanChat.AllowsTool(name) {
			t.Errorf("unexpected role admission for %s", name)
		}
		if want != Board && Board.AllowsTool(name) {
			t.Errorf("board unexpectedly admits %s", name)
		}
	}
	routes, err := ParseRoutes(`{"board":"http://steadmesh-board.steadmesh-system.svc:8080","memory":"https://memory.example"}`)
	if err != nil || len(routes) != 2 || routes[Board].Hostname() != "steadmesh-board.steadmesh-system.svc" {
		t.Fatalf("routes=%v err=%v", routes, err)
	}
	for _, raw := range []string{
		`{"core":"http://service"}`, `{"unrecognised":"http://service"}`,
		`{"board":"file:///etc/passwd"}`, `{"board":"http://user:pass@service"}`,
		`{"board":"http://service/path"}`, `{"board":"http://service/?x=y"}`,
		`{"board":"http://service/#path"}`, `{"board":4}`,
	} {
		if _, err := ParseRoutes(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
