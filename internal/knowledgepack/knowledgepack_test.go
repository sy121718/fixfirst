package knowledgepack

import (
	"strings"
	"testing"
)

func TestEntriesAreStableAndNonEmpty(t *testing.T) {
	entries := Entries()
	if len(entries) < 10 {
		t.Fatalf("内置知识条目过少: %d", len(entries))
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.ID == "" || seen[entry.ID] {
			t.Fatalf("条目 ID 为空或重复: %q", entry.ID)
		}
		seen[entry.ID] = true
		if entry.Kind != "reference" || !strings.HasPrefix(entry.Source, SourcePrefix) {
			t.Fatalf("条目元数据错误: %+v", entry)
		}
		if len([]rune(entry.Title)) < 4 || len([]rune(entry.Text)) < 80 {
			t.Fatalf("条目内容过短: %s", entry.Title)
		}
		for _, forbidden := range []string{"sk-", "wpmcp_", "Bearer ", "access_token="} {
			if strings.Contains(entry.Text, forbidden) || strings.Contains(entry.Source, forbidden) {
				t.Fatalf("内置知识不应包含凭据样式的值: %s", entry.Title)
			}
		}
	}
}
