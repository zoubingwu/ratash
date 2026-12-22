package config

import (
	linked "container/list"
	"slices"

	"github.com/zoubingwu/ratash/internal/state"
)

// Replay edits in order so later edits can refer to locally inserted rules.
// A missing or ambiguous target stays dormant until it is unique again.
func overlay(base []string, edits []state.RuleEdit) ([]string, error) {
	if len(base) > 20000 {
		return nil, ErrInvalid
	}
	if len(edits) == 0 {
		return base, nil
	}
	var rows linked.List
	index := make(map[string]*linked.Element, len(base))
	for _, rule := range base {
		item := rows.PushBack(rule)
		if _, exists := index[rule]; exists {
			item = nil
		}
		index[rule] = item
	}
	for _, edit := range edits {
		target := index[edit.Target]
		if _, exists := index[edit.Rule]; exists && edit.Kind != "remove" {
			continue
		}
		switch edit.Kind {
		case "prepend":
			index[edit.Rule] = rows.PushFront(edit.Rule)
		case "append":
			index[edit.Rule] = rows.PushBack(edit.Rule)
		case "before", "after", "replace", "remove":
			if target == nil {
				continue
			}
			switch edit.Kind {
			case "before":
				index[edit.Rule] = rows.InsertBefore(edit.Rule, target)
			case "after":
				index[edit.Rule] = rows.InsertAfter(edit.Rule, target)
			case "replace":
				delete(index, edit.Target)
				target.Value = edit.Rule
				index[edit.Rule] = target
			case "remove":
				delete(index, edit.Target)
				rows.Remove(target)
			}
		default:
			return nil, ErrInvalid
		}
	}
	if rows.Len() > 20000 {
		return nil, ErrInvalid
	}
	result := make([]string, 0, rows.Len())
	for item := rows.Front(); item != nil; item = item.Next() {
		result = append(result, item.Value.(string))
	}
	return result, nil
}

func (m Mutation) Edit() state.RuleEdit {
	switch m.Action {
	case "removed":
		return state.RuleEdit{Kind: "remove", Target: m.Rule}
	case "replaced":
		return state.RuleEdit{Kind: "replace", Target: m.Old, Rule: m.Rule}
	default:
		return state.RuleEdit{Kind: m.Position, Target: m.Anchor, Rule: m.Rule}
	}
}

// Legacy state only recorded the effective list. Keep shared rules in order,
// suppress the rest of the base and insert local runs beside retained rules.
// Leave the old list intact if duplicates make exact reconstruction impossible.
func InferEdits(raw []byte, saved []string) *state.RuleOverrides {
	m, err := parse(raw)
	if err != nil {
		return nil
	}
	base, err := profileRules(m)
	if err != nil || len(base) > 20000 {
		return nil
	}

	positions := make(map[string]int, len(saved))
	for i, rule := range saved {
		positions[rule] = i
	}
	edits := []state.RuleEdit{}
	next := 0
	for _, rule := range base {
		pos, ok := positions[rule]
		if !ok || pos < next {
			edits = append(edits, state.RuleEdit{Kind: "remove", Target: rule})
			continue
		}
		next = pos + 1
	}
	retained, err := overlay(base, edits)
	if err != nil {
		return nil
	}
	next = 0
	for i, rule := range saved {
		if next < len(retained) && rule == retained[next] {
			next++
			continue
		}
		edit := state.RuleEdit{Kind: "append", Rule: rule}
		if next == 0 && i == 0 {
			edit.Kind = "prepend"
		} else if next == 0 {
			edit.Kind = "after"
			edit.Target = saved[i-1]
		} else if next < len(retained) {
			edit.Kind = "before"
			edit.Target = retained[next]
		}
		edits = append(edits, edit)
	}
	if got, err := overlay(base, edits); err != nil || !slices.Equal(got, saved) {
		return nil
	}
	return &state.RuleOverrides{Edits: edits}
}
