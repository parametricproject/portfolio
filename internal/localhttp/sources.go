package localhttp

import (
	"encoding/json"
	"net/http"
	"strings"

	"portfolio/internal/core"
)

func sourceCommand(w http.ResponseWriter, r *http.Request) (core.SourceCommand, bool) {
	var in core.SourceCommand
	var raw json.RawMessage
	if !decodeLimited(w, r, &raw, 1500<<10) {
		return in, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(raw, &in) != nil {
		fail(w, 400, "invalid_source")
		return in, false
	}
	required, optional := "action", ""
	switch in.Action {
	case "domain":
		optional = "key"
		required += " name"
	case "schema":
		required += " parentId name valueType"
	case "entity":
		required += " domain name"
		optional = "alias aliases key"
	case "attribute":
		required += " parentId name value"
		optional = "schemaId valueType"
	case "import":
		required += " name data"
		optional = "parentId"
	case "folder":
		required += " name"
		optional = "parentId"
	case "move":
		required += " id revision parentId"
	case "update":
		required += " id revision name"
		optional = "alias aliases key value"
	case "delete":
		required += " id revision confirm"
	default:
		fail(w, 400, "invalid_source")
		return in, false
	}
	for _, key := range strings.Fields(required) {
		if value, ok := fields[key]; !ok || string(value) == "null" {
			fail(w, 400, "invalid_source")
			return in, false
		}
		delete(fields, key)
	}
	for _, key := range strings.Fields(optional) {
		if value, ok := fields[key]; ok && string(value) != "null" {
			delete(fields, key)
		}
	}
	if len(fields) != 0 {
		fail(w, 400, "invalid_source")
		return in, false
	}
	return in, true
}
