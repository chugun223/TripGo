package kafka

import (
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
)

type Headers []kgo.RecordHeader

func (h Headers) Get(key string) string {
	for i := len(h) - 1; i >= 0; i-- {
		if strings.EqualFold(h[i].Key, key) {
			return string(h[i].Value)
		}
	}
	return ""
}

func (h *Headers) Set(key, value string) {
	for i := range *h {
		if strings.EqualFold((*h)[i].Key, key) {
			(*h)[i].Value = []byte(value)
			return
		}
	}
	*h = append(*h, kgo.RecordHeader{Key: key, Value: []byte(value)})
}

func (h Headers) Keys() []string {
	keys := make([]string, 0, len(h))
	seen := make(map[string]struct{}, len(h))
	for _, header := range h {
		if _, exists := seen[header.Key]; exists {
			continue
		}
		seen[header.Key] = struct{}{}
		keys = append(keys, header.Key)
	}
	return keys
}

func headerValue(headers []kgo.RecordHeader, key string) string {
	return Headers(headers).Get(key)
}
