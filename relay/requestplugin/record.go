package requestplugin

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/pkg/requestpatch"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/tidwall/gjson"
)

// Bounds of one public record entry.
const (
	maxRecordChanges    = 20
	maxRecordPathRunes  = 256
	maxRecordValueRunes = 64
)

// pluginName is the plugin name a log shows, in every locale it has.
func pluginName(meta jsplugin.Meta) map[string]string {
	if len(meta.NameI18n) > 0 {
		return maps.Clone(meta.NameI18n)
	}
	return map[string]string{"en": meta.Name}
}

// recorded reports an entry that changed the request or the answer, found
// something or stopped it, or looked at its attachments; the public record
// leaves out the others.
func recorded(entry relaycommon.RequestPluginRecord) bool {
	return len(entry.Changes) > 0 || entry.Headers != nil || entry.ReasoningEffort != "" ||
		len(entry.Media) > 0 || len(entry.Attachments) > 0 || entry.Masked > 0 || len(entry.Findings) > 0 || entry.Rejected != nil || entry.Unchecked
}

// describeChanges lists the json.patch operations of effects as users read
// them, the first 20 and the count of the rest. before and after are the
// body around the effects; they tell array items from object members.
func describeChanges(effects []requestpatch.Effect, before, after []byte) ([]relaycommon.RequestPluginChange, int) {
	var ops []requestpatch.Operation
	more := 0
	root := &pathNode{}
	for _, effect := range effects {
		if effect.Type != requestpatch.EffectJSONPatch {
			continue
		}
		for _, op := range effect.Ops {
			if op.Op == "test" {
				continue
			}
			if len(ops) == maxRecordChanges {
				more++
				continue
			}
			ops = append(ops, op)
			root.add(op.Path)
			root.add(op.From)
		}
	}
	if len(ops) == 0 {
		return nil, more
	}
	root.read(gjson.Parse(common.ByteSliceToString(before)))
	root.read(gjson.Parse(common.ByteSliceToString(after)))
	changes := make([]relaycommon.RequestPluginChange, 0, len(ops))
	for _, op := range ops {
		change := relaycommon.RequestPluginChange{Op: op.Op, Path: root.dotted(op.Path), Pointer: op.Path}
		switch op.Op {
		case "move", "copy":
			change.From = root.dotted(op.From)
		case "add", "replace":
			describeValue(&change, op.Value)
		}
		changes = append(changes, change)
	}
	return changes, more
}

// describeValue shows a short scalar new value as it is, and only the type
// and length of any other.
func describeValue(change *relaycommon.RequestPluginChange, raw []byte) {
	value := gjson.ParseBytes(raw)
	length := 0
	switch {
	case value.Type == gjson.String && utf8.RuneCountInString(value.Str) <= maxRecordValueRunes,
		value.Type == gjson.Number, value.Type == gjson.True, value.Type == gjson.False, value.Type == gjson.Null:
		change.Value = append([]byte(nil), value.Raw...)
		return
	case value.Type == gjson.String:
		change.Type, length = "string", utf8.RuneCountInString(value.Str)
	case value.IsArray():
		change.Type, length = "array", len(value.Array())
	default:
		change.Type = "object"
		value.ForEach(func(_, _ gjson.Result) bool {
			length++
			return true
		})
	}
	change.Length = &length
}

// pathNode is a value that JSON Pointers pass through. The pointers of a
// record share one tree, so each body is read once, however many there are.
type pathNode struct {
	// array tells an array from an object once a body has the value (known).
	array, known bool
	children     map[string]*pathNode
}

// pointerTokens are the unescaped tokens of a JSON Pointer.
func pointerTokens(pointer string) []string {
	tokens := strings.Split(pointer, "/")[1:]
	for index, token := range tokens {
		tokens[index] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}
	return tokens
}

// add puts the values that hold the tokens of pointer under p.
func (p *pathNode) add(pointer string) {
	tokens := pointerTokens(pointer)
	for index := range len(tokens) - 1 {
		child := p.children[tokens[index]]
		if child == nil {
			child = &pathNode{}
			if p.children == nil {
				p.children = map[string]*pathNode{}
			}
			p.children[tokens[index]] = child
		}
		p = child
	}
}

// read learns from value, which is p in one body, which values under p are
// arrays; what an earlier body told stands.
func (p *pathNode) read(value gjson.Result) {
	if !value.IsArray() && !value.IsObject() {
		return
	}
	if !p.known {
		p.array, p.known = value.IsArray(), true
	}
	if len(p.children) == 0 {
		return
	}
	// The first of duplicate members counts.
	members, items := map[string]*pathNode{}, map[int]*pathNode{}
	for token, child := range p.children {
		if index, err := strconv.Atoi(token); value.IsObject() {
			members[token] = child
		} else if err == nil && strconv.Itoa(index) == token {
			items[index] = child
		}
	}
	index := 0
	value.ForEach(func(key, member gjson.Result) bool {
		if child := members[key.Str]; child != nil {
			child.read(member)
			delete(members, key.Str)
		}
		if child := items[index]; child != nil {
			child.read(member)
			delete(items, index)
		}
		index++
		return len(members)+len(items) > 0
	})
}

// dotted renders a JSON Pointer added to p as a.b[1].c. An array item takes
// brackets: a token whose parent is an array in the first body that has the
// parent, or, where no body has it, a token that is an index.
func (p *pathNode) dotted(pointer string) string {
	var path strings.Builder
	for _, token := range pointerTokens(pointer) {
		array := p != nil && p.array
		if p == nil || !p.known {
			_, err := strconv.Atoi(token)
			array = token == "-" || err == nil
		}
		if array {
			path.WriteString("[" + token + "]")
		} else {
			if path.Len() > 0 {
				path.WriteByte('.')
			}
			path.WriteString(token)
		}
		if p != nil {
			p = p.children[token]
		}
	}
	text := path.String()
	if utf8.RuneCountInString(text) > maxRecordPathRunes {
		text = string([]rune(text)[:maxRecordPathRunes])
	}
	return text
}

// describeHeaders names the headers header.patch effects set and removed.
func describeHeaders(effects []requestpatch.Effect) *relaycommon.RequestPluginHeaderChange {
	var set, removed []string
	for _, effect := range effects {
		for name := range effect.Set {
			set = append(set, strings.ToLower(strings.TrimSpace(name)))
		}
		for _, name := range effect.Remove {
			removed = append(removed, strings.ToLower(strings.TrimSpace(name)))
		}
	}
	if len(set) == 0 && len(removed) == 0 {
		return nil
	}
	slices.Sort(set)
	slices.Sort(removed)
	return &relaycommon.RequestPluginHeaderChange{Set: slices.Compact(set), Remove: slices.Compact(removed)}
}
