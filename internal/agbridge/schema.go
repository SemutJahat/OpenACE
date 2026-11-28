package agbridge

// geminiSchemaKeys are the JSON Schema keys Cloud Code accepts in a function
// declaration. anyOf, oneOf and const are left out on purpose: unions are
// flattened first (the Claude routes reject them) and const becomes enum.
var geminiSchemaKeys = map[string]bool{
	"type": true, "format": true, "title": true, "description": true, "nullable": true,
	"enum": true, "maxItems": true, "minItems": true, "properties": true, "required": true,
	"propertyOrdering": true, "minProperties": true, "maxProperties": true, "items": true,
}

// cleanSchema turns a tool's JSON Schema into one Cloud Code accepts on every
// route: unwrap a parametersJsonSchema/parameters wrapper, flatten unions and
// type arrays, then keep only Gemini's keys. The input is not changed.
func cleanSchema(s map[string]any) map[string]any {
	if s == nil {
		return nil
	}
	if _, typed := s["type"]; !typed && s["properties"] == nil {
		for _, k := range []string{"parametersJsonSchema", "parameters"} {
			if inner, ok := s[k].(map[string]any); ok {
				s = inner
				break
			}
		}
	}
	return sanitizeSchema(flattenSchema(s))
}

// flattenSchema returns a copy of s with every anyOf/oneOf replaced by one
// branch (the first object branch, else the first non-null one) and every
// type array reduced to its first non-null type. A null member anywhere
// becomes nullable.
func flattenSchema(s map[string]any) map[string]any {
	out := make(map[string]any, len(s))
	var branches []any
	for k, v := range s {
		switch k {
		case "anyOf", "oneOf":
			if b, ok := v.([]any); ok && branches == nil {
				branches = b
			}
		case "properties":
			if props, ok := v.(map[string]any); ok {
				np := make(map[string]any, len(props))
				for name, p := range props {
					if pm, ok := p.(map[string]any); ok {
						np[name] = flattenSchema(pm)
					}
				}
				out[k] = np
			}
		case "items":
			switch it := v.(type) {
			case map[string]any:
				out[k] = flattenSchema(it)
			case []any: // tuple form: keep the first schema
				if len(it) > 0 {
					if im, ok := it[0].(map[string]any); ok {
						out[k] = flattenSchema(im)
					}
				}
			}
		case "type":
			t, nullable := pickType(v)
			if t != "" {
				out[k] = t
			}
			if nullable {
				out["nullable"] = true
			}
		default:
			out[k] = v
		}
	}
	if branches != nil {
		mergeBranch(out, branches)
	}
	return out
}

// pickType reduces a type value to one type name, reporting a null member.
func pickType(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		if t == "null" {
			return "", true
		}
		return t, false
	case []any:
		first, nullable := "", false
		for _, e := range t {
			name, _ := e.(string)
			switch {
			case name == "null":
				nullable = true
			case name != "" && first == "":
				first = name
			}
		}
		return first, nullable
	}
	return "", false
}

// mergeBranch copies the chosen union branch into out, keeping keys out
// already has (such as the parent's description).
func mergeBranch(out map[string]any, branches []any) {
	var object, other map[string]any
	for _, b := range branches {
		bm, ok := b.(map[string]any)
		if !ok {
			continue
		}
		f := flattenSchema(bm)
		if f["nullable"] == true {
			out["nullable"] = true
		}
		isNull := len(f) == 1 && f["nullable"] == true
		switch {
		case object == nil && (f["type"] == "object" || f["properties"] != nil):
			object = f
		case other == nil && !isNull:
			other = f
		}
	}
	pick := object
	if pick == nil {
		pick = other
	}
	for k, v := range pick {
		if _, has := out[k]; !has {
			out[k] = v
		}
	}
}

// sanitizeSchema keeps Gemini's keys only, recursively, after flattening.
func sanitizeSchema(s map[string]any) map[string]any {
	out := make(map[string]any, len(s))
	for k, v := range s {
		switch {
		case k == "properties":
			props, _ := v.(map[string]any)
			np := make(map[string]any, len(props))
			for name, p := range props {
				if pm, ok := p.(map[string]any); ok {
					np[name] = sanitizeSchema(pm)
				}
			}
			out[k] = np
		case k == "items":
			if im, ok := v.(map[string]any); ok {
				out[k] = sanitizeSchema(im)
			}
		case geminiSchemaKeys[k]:
			out[k] = v
		}
	}
	if c, ok := s["const"]; ok && out["enum"] == nil {
		out["enum"] = []any{c}
	}
	// Cloud Code takes string enum values only: a boolean or number enum is
	// refused as an invalid argument.
	if enum, ok := out["enum"].([]any); ok {
		var keep []any
		if t, typed := out["type"]; !typed || t == "string" {
			for _, e := range enum {
				if str, ok := e.(string); ok {
					keep = append(keep, str)
				}
			}
		}
		if len(keep) == 0 {
			delete(out, "enum")
		} else {
			out["enum"] = keep
		}
	}
	if req, ok := out["required"].([]any); ok {
		props, _ := out["properties"].(map[string]any)
		var keep []any
		for _, r := range req {
			if name, ok := r.(string); ok && props[name] != nil {
				keep = append(keep, name)
			}
		}
		if len(keep) == 0 {
			delete(out, "required")
		} else {
			out["required"] = keep
		}
	} else {
		delete(out, "required")
	}
	if out["type"] == "array" && out["items"] == nil {
		out["items"] = map[string]any{}
	}
	return out
}
