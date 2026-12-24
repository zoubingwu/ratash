package main

import (
	"encoding/json"
	"testing"
)

func TestTrayGroupHierarchy(t *testing.T) {
	d := testDesktop()
	d.status.Group.Value = "local::Manual"
	var data traySnapshot
	err := json.Unmarshal([]byte(`{"mode":"rule","groups":[
 {"name":"local::Manual","current_member":"local::Auto","active":true,"selectable":true,"nodes":[{"id":"auto","name":"local::Auto"}]},
 {"name":"local::Auto","current_member":"local::Japan","nodes":[{"id":"jp","name":"local::Japan"}]},
 {"name":"local::Extra","source_name":"Local","selectable":true,"nodes":[{"id":"extra","name":"local::Japan"}]}]}`), &data)
	if err != nil {
		t.Fatal(err)
	}
	m := d.proxyMenu(&data)
	rows := m.Submenu
	if m.Badge != "Auto" || len(rows) != 7 || rows[0].Label != "Work · Active" || rows[1].Submenu[0].Disabled || !rows[1].Submenu[0].Checked {
		t.Fatal("missing active selection")
	}
	if rows[3].Label != "Selected by Manual" || !rows[4].Submenu[0].Disabled {
		t.Fatal("automatic group must be read-only")
	}
	other := rows[6]
	if other.Label != "Other groups" || other.Click != nil || len(other.Submenu) != 2 || other.Submenu[1].Label != "Extra" {
		t.Fatal("expected a native submenu containing only unused groups")
	}
}
