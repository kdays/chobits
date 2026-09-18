package apppolicy

import "testing"

func TestMatchPath(t *testing.T) {
	t.Parallel()

	topicInfo := []PathRule{{Methods: []string{"POST"}, Path: "/api/topic/info"}}
	topicStar := []PathRule{{Methods: []string{"*"}, Path: "/api/topic/*"}}
	topicDeep := []PathRule{{Methods: []string{"POST"}, Path: "/api/topic/**"}}
	mixed := []PathRule{
		{Methods: []string{"POST"}, Path: "/api/topic/info"},
		{Methods: []string{"GET"}, Path: "/api/topic/list"},
	}

	tests := []struct {
		name   string
		mode   string
		rules  []PathRule
		method string
		path   string
		want   bool
	}{
		{"full skips path", ModeFull, nil, "DELETE", "/api/manage/delete", true},
		{"allowlist posts topic info", ModeAllowlist, topicInfo, "POST", "/api/topic/info", true},
		{"allowlist rejects other path", ModeAllowlist, topicInfo, "POST", "/api/topic/list", false},
		{"allowlist rejects other method", ModeAllowlist, topicInfo, "GET", "/api/topic/info", false},
		{"allowlist conceptual topic info still needs real path", ModeAllowlist, []PathRule{{Methods: []string{"POST"}, Path: "/topic/info"}}, "POST", "/api/topic/info", false},
		{"allowlist exact conceptual path", ModeAllowlist, []PathRule{{Methods: []string{"POST"}, Path: "/topic/info"}}, "POST", "/topic/info", true},
		{"single star one segment", ModeAllowlist, topicStar, "GET", "/api/topic/info", true},
		{"single star rejects extra segment", ModeAllowlist, topicStar, "GET", "/api/topic/info/extra", false},
		{"double star remaining", ModeAllowlist, topicDeep, "POST", "/api/topic/info/extra", true},
		{"double star same depth", ModeAllowlist, topicDeep, "POST", "/api/topic/info", true},
		{"double star prefix mismatch", ModeAllowlist, topicDeep, "POST", "/api/user/info", false},
		{"denylist blocks listed", ModeDenylist, topicInfo, "POST", "/api/topic/info", false},
		{"denylist allows unlisted", ModeDenylist, topicInfo, "POST", "/api/topic/list", true},
		{"query stripped", ModeAllowlist, topicInfo, "POST", "/api/topic/info?x=1", true},
		{"slash collapse", ModeAllowlist, topicInfo, "POST", "//api/topic/info/", true},
		{"empty deny", ModeAllowlist, mixed, "POST", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := MatchPath(tt.mode, tt.rules, tt.method, tt.path)
			if got != tt.want {
				t.Fatalf("MatchPath(%q,%s %s)=%v want %v", tt.mode, tt.method, tt.path, got, tt.want)
			}
		})
	}
}
