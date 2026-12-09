package erroringest

import (
	"encoding/json"
	"math"
)

// Frame is one stack frame of a stored event. Lineno and Colno are 1-based, 0 when unknown.
type Frame struct {
	Filename string
	AbsPath  string
	Module   string
	Function string
	Lineno   int
	Colno    int
	InApp    *bool
}

// Exception is one exception of a stored event with its frames, oldest first.
type Exception struct {
	Type   string
	Value  string
	Frames []Frame
}

// Exceptions reads the stack traces of a stored event. It is tolerant: a field of
// the wrong type is skipped, so one odd SDK value never hides a whole stack.
func Exceptions(raw []byte) (platform string, out []Exception) {
	// ref: 0d4a8c568722
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return "", nil
	}
	list, ok := doc["exception"].([]any)
	if !ok {
		wrapper, _ := doc["exception"].(map[string]any)
		list, _ = wrapper["values"].([]any)
	}
	for _, item := range list {
		v, ok := item.(map[string]any)
		if !ok {
			continue
		}
		ex := Exception{Type: text(v["type"]), Value: text(v["value"])}
		trace, _ := v["stacktrace"].(map[string]any)
		frames, _ := trace["frames"].([]any)
		for _, f := range frames {
			m, ok := f.(map[string]any)
			if !ok {
				continue
			}
			frame := Frame{
				Filename: text(m["filename"]), AbsPath: text(m["abs_path"]), Module: text(m["module"]),
				Function: text(m["function"]), Lineno: position(m["lineno"]), Colno: position(m["colno"]),
			}
			if in, ok := m["in_app"].(bool); ok {
				frame.InApp = &in
			}
			ex.Frames = append(ex.Frames, frame)
		}
		out = append(out, ex)
	}
	return text(doc["platform"]), out
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func position(v any) int {
	n, ok := v.(float64)
	if !ok || n < 1 || n > math.MaxInt32 {
		return 0
	}
	return int(n)
}
