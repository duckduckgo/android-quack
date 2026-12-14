package recipe

import (
	"encoding/json"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	masked              = "***"
	shortestSecretRunes = 6
)

type secrets struct {
	values map[string]bool
}

func (s *secrets) remember(values ...string) {
	for _, value := range values {
		if utf8.RuneCountInString(value) < shortestSecretRunes {
			continue
		}
		if s.values == nil {
			s.values = map[string]bool{}
		}
		s.values[value] = true
	}
}

func (s *secrets) maskText(text string) string {
	forms := map[string]bool{}
	for value := range s.values {
		forms[value] = true
		if quoted, err := jsontext.AppendQuote(nil, value); err == nil {
			forms[string(quoted[1:len(quoted)-1])] = true
		}
	}
	if len(forms) == 0 {
		return text
	}
	// Longer forms come first so a secret containing another is masked whole.
	patterns := slices.SortedFunc(maps.Keys(forms), func(a string, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(patterns))
	for _, pattern := range patterns {
		pairs = append(pairs, pattern, masked)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

func (s *secrets) maskJSON(data json.RawMessage) json.RawMessage {
	if data == nil {
		return nil
	}
	result := make(json.RawMessage, 0, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] != '"' {
			result = append(result, data[i])
			continue
		}
		end := i + 1
		for ; end < len(data) && data[end] != '"'; end++ {
			if data[end] == '\\' {
				end++
			}
		}
		literal := data[i:min(end+1, len(data))]
		result = append(result, s.maskLiteral(literal)...)
		i = end
	}
	return result
}

func (s *secrets) maskLiteral(literal []byte) []byte {
	text, err := jsontext.AppendUnquote(nil, literal)
	if err != nil {
		return literal
	}
	hidden := s.maskText(string(text))
	if hidden == string(text) {
		return literal
	}
	quoted, err := jsontext.AppendQuote(nil, hidden)
	if err != nil {
		return literal
	}
	return quoted
}
