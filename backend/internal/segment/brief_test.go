package segment_test

import (
	"testing"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/segment"
)

func TestCleanBrief(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		brief string
		want  string
	}{
		{"zero-width space", "Istan\u200bbul", "Istanbul"},
		{"zero-width joiners", "Istan\u200c\u200dbul", "Istanbul"},
		{"word joiner and byte order mark", "\ufeffIstan\u2060bul", "Istanbul"},
		{"soft hyphen", "Istan\u00adbul", "Istanbul"},
		{"writing direction", "\u202eIstanbul\u202c", "Istanbul"},
		{"hidden text in tag characters", "Istanbul\U000e0061\U000e006c\U000e006c", "Istanbul"},
		{"variation selectors", "Istan\ufe0fbul\U000e0100", "Istanbul"},
		{"blank letter", "Istan\u3164bul", "Istanbul"},
		{"control characters", "Istan\x00\x1bbul", "Istanbul"},
		{"nothing else", "\u200b\u2060\ufeff", ""},

		{"visible text stays", "İstanbul'da %30 – \"indirim\" 🙂\n\tşimdi!", "İstanbul'da %30 – \"indirim\" 🙂\n\tşimdi!"},
		{"separate accent stays", "I\u0307stanbul", "I\u0307stanbul"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := segment.CleanBrief(tt.brief); got != tt.want {
				t.Errorf("CleanBrief(%q) = %q, want %q", tt.brief, got, tt.want)
			}
		})
	}
}
