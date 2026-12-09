package stats

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// OTLP/HTTP JSON (ExportLogsServiceRequest), only the fields used here. Integers may arrive as JSON
// strings (proto3 JSON mapping) or numbers.
type otlpLogs struct {
	ResourceLogs []struct {
		Resource struct {
			Attributes []otlpKV `json:"attributes"`
		} `json:"resource"`
		ScopeLogs []struct {
			LogRecords []struct {
				TimeUnixNano         json.RawMessage `json:"timeUnixNano"`
				ObservedTimeUnixNano json.RawMessage `json:"observedTimeUnixNano"`
				Body                 otlpValue       `json:"body"`
				Attributes           []otlpKV        `json:"attributes"`
			} `json:"logRecords"`
		} `json:"scopeLogs"`
	} `json:"resourceLogs"`
}

type otlpKV struct {
	Key   string    `json:"key"`
	Value otlpValue `json:"value"`
}

type otlpValue struct {
	StringValue *string         `json:"stringValue"`
	IntValue    json.RawMessage `json:"intValue"`
	DoubleValue *float64        `json:"doubleValue"`
	BoolValue   *bool           `json:"boolValue"`
}

func (v otlpValue) str() string {
	switch {
	case v.StringValue != nil:
		return *v.StringValue
	case len(v.IntValue) > 0:
		return strings.Trim(string(v.IntValue), `"`)
	case v.DoubleValue != nil:
		return strconv.FormatFloat(*v.DoubleValue, 'f', -1, 64)
	case v.BoolValue != nil:
		return strconv.FormatBool(*v.BoolValue)
	}
	return ""
}

func (v otlpValue) float() (float64, bool) {
	if v.DoubleValue != nil {
		return *v.DoubleValue, true
	}
	f, err := strconv.ParseFloat(v.str(), 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

type attrs map[string]otlpValue

func attrsOf(kvs []otlpKV, into attrs) attrs {
	for _, kv := range kvs {
		into[kv.Key] = kv.Value
	}
	return into
}

func (a attrs) str(k string) string { return a[k].str() }

// int returns a non-negative count, clamped to [0, 1e12].
func (a attrs) int(k string) int64 {
	f, ok := a[k].float()
	if !ok || f < 0 {
		return 0
	}
	return int64(math.Min(f, 1e12))
}

func unixNano(raw json.RawMessage) (time.Time, bool) {
	n, err := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}, false
	}
	return time.Unix(0, n).UTC(), true
}

// eventKinds maps Claude Code event names (without the "claude_code." prefix) to stored kinds.
var eventKinds = map[string]Kind{"api_request": KindAPIRequest, "tool_result": KindToolResult, "user_prompt": KindUserPrompt}

// parseLogs extracts the stored events from an OTLP JSON body. Records of other events, and
// records without a session, are skipped. Only numbers and identifiers are kept (FR-100).
func parseLogs(body []byte, now time.Time) ([]Event, error) {
	var req otlpLogs
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&req); err != nil {
		return nil, err
	}
	var out []Event
	for _, rl := range req.ResourceLogs {
		res := attrsOf(rl.Resource.Attributes, attrs{})
		for _, sl := range rl.ScopeLogs {
			for _, lr := range sl.LogRecords {
				a := attrsOf(lr.Attributes, attrs{})
				name := a.str("event.name")
				if name == "" {
					name = lr.Body.str()
				}
				kind, ok := eventKinds[strings.TrimPrefix(name, "claude_code.")]
				if !ok {
					continue
				}
				session := a.str("session.id")
				if session == "" {
					session = res.str("session.id")
				}
				if session == "" || len(session) > 200 {
					continue
				}
				at, ok := time.Time{}, false
				if ts := a.str("event.timestamp"); ts != "" {
					if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
						at, ok = t.UTC(), true
					}
				}
				if !ok {
					at, ok = unixNano(lr.TimeUnixNano)
				}
				if !ok {
					at, ok = unixNano(lr.ObservedTimeUnixNano)
				}
				if !ok {
					at = now.UTC()
				}
				e := Event{At: at, Session: session, Kind: kind, DurationMS: a.int("duration_ms")}
				switch kind {
				case KindAPIRequest:
					e.Model = clip(a.str("model"), 100)
					e.Usage = Usage{Requests: 1, Input: a.int("input_tokens"), Output: a.int("output_tokens"),
						CacheRead: a.int("cache_read_tokens"), CacheCreation: a.int("cache_creation_tokens")}
					if micros := a.int("cost_usd_micros"); micros > 0 {
						e.Usage.CostMicros = micros
					} else if f, ok := a["cost_usd"].float(); ok && f > 0 {
						e.Usage.CostMicros = int64(math.Round(math.Min(f, 1e6) * 1e6))
					}
				case KindToolResult:
					e.Tool = clip(a.str("tool_name"), 100)
					e.Success = a.str("success") == "true"
				}
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
