package ytmusic

import (
	"maps"
	"slices"
	"strings"
)

// node is a part of an answer. Looking for something that isn't there gives an empty
// node, so an answer YouTube has changed reads as nothing instead of failing.
type node struct {
	value any
}

// at follows names into objects and numbers into lists. -1 is the last one in a list.
func (part node) at(path ...any) node {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, _ := part.value.(map[string]any)
			part = node{object[step]}
		case int:
			items := part.items()
			if step < 0 {
				step += len(items)
			}
			if step < 0 || step >= len(items) {
				return node{}
			}
			part = items[step]
		}
	}
	return part
}

func (part node) exists() bool {
	return part.value != nil
}

func (part node) items() []node {
	list, _ := part.value.([]any)
	items := make([]node, len(list))
	for position, value := range list {
		items[position] = node{value}
	}
	return items
}

func (part node) string() string {
	text, _ := part.value.(string)
	return text
}

// text joins the pieces YouTube cuts its texts into.
func (part node) text() string {
	var words strings.Builder
	for _, run := range part.at("runs").items() {
		words.WriteString(run.at("text").string())
	}
	return strings.TrimSpace(strings.ReplaceAll(words.String(), "\r\n", "\n"))
}

// all returns everything called name, however deep. Lists keep their order.
func (part node) all(name string) []node {
	var found []node
	switch value := part.value.(type) {
	case []any:
		for _, item := range value {
			found = append(found, node{item}.all(name)...)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if key == name {
				found = append(found, node{value[key]})
				continue
			}
			found = append(found, node{value[key]}.all(name)...)
		}
	}
	return found
}

// first returns the first thing called name, however deep.
func (part node) first(name string) node {
	if found := part.all(name); len(found) > 0 {
		return found[0]
	}
	return node{}
}
