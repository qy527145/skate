package app

import "encoding/json"

func jsonMarshalCanonical(v any) ([]byte, error) { return json.Marshal(v) }

func jsonUnmarshal(raw string, v any) error { return json.Unmarshal([]byte(raw), v) }
