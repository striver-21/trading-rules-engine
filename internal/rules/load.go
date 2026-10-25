package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Rule file format:
//
//	{
//	  "rules": [
//	    {
//	      "name": "buy-dip",
//	      "description": "optional",
//	      "symbols": ["ACME"],
//	      "enabled": true,
//	      "condition": {"type": "and", "conditions": [
//	        {"field": "price", "op": "<", "value": 100},
//	        {"type": "sma", "period": 10, "op": "<", "offset_pct": -1}
//	      ]},
//	      "action": {"side": "buy", "quantity": 10}
//	    }
//	  ]
//	}
//
// Condition types: compare (the default when "field" is present), between,
// sma, and, or. Unknown keys are rejected so typos fail loudly.

type fileJSON struct {
	Rules []ruleJSON `json:"rules"`
}

type ruleJSON struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Symbols     []string        `json:"symbols"`
	Enabled     *bool           `json:"enabled"`
	Condition   json.RawMessage `json:"condition"`
	Action      actionJSON      `json:"action"`
}

type actionJSON struct {
	Side     string  `json:"side"`
	Quantity float64 `json:"quantity"`
}

type condJSON struct {
	Type       string            `json:"type"`
	Field      string            `json:"field"`
	Op         string            `json:"op"`
	Value      *float64          `json:"value"`
	Low        *float64          `json:"low"`
	High       *float64          `json:"high"`
	Period     int               `json:"period"`
	OffsetPct  float64           `json:"offset_pct"`
	Conditions []json.RawMessage `json:"conditions"`
}

// LoadFile reads and validates a rule file from disk.
func LoadFile(path string) ([]Rule, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	rs, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return rs, nil
}

// Parse decodes a rule file. It is strict: unknown fields, duplicate names,
// unknown condition types and invalid actions are errors.
func Parse(r io.Reader) ([]Rule, error) {
	var raw fileJSON
	if err := strictDecode(r, &raw); err != nil {
		return nil, err
	}
	if len(raw.Rules) == 0 {
		return nil, errors.New("rule file contains no rules")
	}
	seen := make(map[string]bool, len(raw.Rules))
	out := make([]Rule, 0, len(raw.Rules))
	for i, rj := range raw.Rules {
		if rj.Name == "" {
			return nil, fmt.Errorf("rules[%d]: missing name", i)
		}
		if seen[rj.Name] {
			return nil, fmt.Errorf("rules[%d]: duplicate rule name %q", i, rj.Name)
		}
		seen[rj.Name] = true
		if len(rj.Condition) == 0 {
			return nil, fmt.Errorf("rule %q: missing condition", rj.Name)
		}
		cond, err := ParseCondition(rj.Condition)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", rj.Name, err)
		}
		rule := Rule{
			Name:        rj.Name,
			Description: rj.Description,
			Symbols:     rj.Symbols,
			Condition:   cond,
			Action:      Action{Side: Side(rj.Action.Side), Quantity: rj.Action.Quantity},
			Enabled:     rj.Enabled == nil || *rj.Enabled,
		}
		if err := rule.Validate(); err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, nil
}

// ParseCondition decodes a single condition object.
func ParseCondition(data []byte) (Condition, error) {
	var cj condJSON
	if err := strictDecode(bytes.NewReader(data), &cj); err != nil {
		return nil, fmt.Errorf("condition: %w", err)
	}
	typ := cj.Type
	if typ == "" && cj.Field != "" {
		typ = "compare"
	}
	switch typ {
	case "compare":
		field, err := ParseField(cj.Field)
		if err != nil {
			return nil, err
		}
		op, err := ParseOp(cj.Op)
		if err != nil {
			return nil, err
		}
		if cj.Value == nil {
			return nil, fmt.Errorf("compare condition on %s needs a value", field)
		}
		return Compare{Field: field, Op: op, Value: *cj.Value}, nil
	case "between":
		field, err := ParseField(cj.Field)
		if err != nil {
			return nil, err
		}
		if cj.Low == nil || cj.High == nil {
			return nil, fmt.Errorf("between condition on %s needs low and high", field)
		}
		if *cj.Low > *cj.High {
			return nil, fmt.Errorf("between condition on %s: low %g > high %g", field, *cj.Low, *cj.High)
		}
		return Between{Field: field, Low: *cj.Low, High: *cj.High}, nil
	case "sma":
		if cj.Period <= 0 {
			return nil, errors.New("sma condition needs period > 0")
		}
		op, err := ParseOp(cj.Op)
		if err != nil {
			return nil, err
		}
		return SMA{Period: cj.Period, Op: op, OffsetPct: cj.OffsetPct}, nil
	case "and", "or":
		if len(cj.Conditions) == 0 {
			return nil, fmt.Errorf("%s condition needs at least one child", typ)
		}
		children := make([]Condition, 0, len(cj.Conditions))
		for _, c := range cj.Conditions {
			child, err := ParseCondition(c)
			if err != nil {
				return nil, err
			}
			children = append(children, child)
		}
		if typ == "and" {
			return And(children), nil
		}
		return Or(children), nil
	case "":
		return nil, errors.New("condition has no type")
	}
	return nil, fmt.Errorf("unknown condition type %q (want compare, between, sma, and, or)", typ)
}

func strictDecode(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing data after JSON value")
	}
	return nil
}
