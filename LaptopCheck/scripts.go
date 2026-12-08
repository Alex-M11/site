package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed scripts/*.ps1
var scriptFS embed.FS

// buildScript збирає повний текст PowerShell-скрипта: спільна преамбула,
// параметри ($P_<ім'я>) і тіло модуля. Скрипти лише читають інформацію.
func buildScript(name string, params map[string]string) (string, error) {
	prelude, err := scriptFS.ReadFile("scripts/prelude.ps1")
	if err != nil {
		return "", err
	}
	body, err := scriptFS.ReadFile("scripts/" + name + ".ps1")
	if err != nil {
		return "", fmt.Errorf("скрипт %s не знайдено", name)
	}
	var b strings.Builder
	b.Write(prelude)
	b.WriteString("\n")
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "$P_%s = '%s'\n", k, strings.ReplaceAll(params[k], "'", "''"))
	}
	b.Write(body)
	b.WriteString("\n")
	return b.String(), nil
}

// extractJSON вирізає JSON-об'єкт зі stdout PowerShell (на випадок службових рядків, BOM тощо).
func extractJSON(out []byte) (json.RawMessage, error) {
	out = bytes.TrimPrefix(out, []byte("\xef\xbb\xbf"))
	start := bytes.IndexByte(out, '{')
	end := bytes.LastIndexByte(out, '}')
	if start < 0 || end < start {
		s := strings.TrimSpace(string(out))
		if len(s) > 300 {
			s = s[:300]
		}
		return nil, fmt.Errorf("скрипт не повернув даних: %s", s)
	}
	raw := out[start : end+1]
	if !json.Valid(raw) {
		return nil, fmt.Errorf("скрипт повернув некоректні дані")
	}
	return json.RawMessage(append([]byte(nil), raw...)), nil
}
