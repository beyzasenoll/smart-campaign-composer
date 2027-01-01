package llm

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/beyzasenoll/smart-campaign-composer/backend/internal/content"
)

// The mock waits this long before each word, so that the marketer sees the texts arrive.
const mockPause = 40 * time.Millisecond

var (
	// Every Turkish brief that the mock understands contains one of these. They see folded words.
	turkishWords = whole(`musterilere|kullanicilara|sepetine|hatirlat|gonder|indirim(?:i)?|hatirlatmasi|yaz|olsun|` +
		`oturan|yasayan|\pL+'?[dt][ae]ki`)

	discountBefore = whole(`(\d+) (?:%|percent)`)
	discountAfter  = whole(`% (\d+)`)
)

// The texts of the mock, in which {discount} is a number. An SMS stays below 70 characters for the longest
// name, so that it is never split.
var (
	englishDraft = content.Draft{
		SMS:     "Hi {{first_name}}, we have news for you. See you soon!",
		Subject: "{{first_name}}, we have news for you",
		Body: "Hi {{first_name}},\n\nWe have news for you, and we didn't want you to miss it.\n\n" +
			"Come and have a look whenever it suits you. We are happy to help if you have a question.\n\nSee you soon!",
	}
	englishDiscount = content.Draft{
		SMS:     "Hi {{first_name}}, enjoy {discount}% off. See you soon!",
		Subject: "{{first_name}}, {discount}% off for you",
		Body: "Hi {{first_name}},\n\nWe have something for you: {discount}% off.\n\n" +
			"Come and have a look whenever it suits you. We are happy to help if you have a question.\n\nSee you soon!",
	}
	turkishDraft = content.Draft{
		SMS:     "Merhaba {{first_name}}, sana haberlerimiz var!",
		Subject: "{{first_name}}, sana haberlerimiz var",
		Body: "Merhaba {{first_name}},\n\nSana haberlerimiz var ve kaçırmanı istemedik.\n\n" +
			"Sana uygun bir zamanda uğrayıp göz atabilirsin. Bir sorun olursa yardımcı olmaktan mutluluk duyarız.\n\nGörüşmek üzere!",
	}
	turkishDiscount = content.Draft{
		SMS:     "Merhaba {{first_name}}, sana özel %{discount} indirim var!",
		Subject: "{{first_name}}, sana özel %{discount} indirim",
		Body: "Merhaba {{first_name}},\n\nSana özel %{discount} indirimimiz var.\n\n" +
			"Sana uygun bir zamanda uğrayıp göz atabilirsin. Bir sorun olursa yardımcı olmaktan mutluluk duyarız.\n\nGörüşmek üzere!",
	}
)

// WriteDraft implements content.Model. The same brief always gets the same texts, word by word. They are in
// Turkish if the brief is, and contain the discount if there is one.
func (Mock) WriteDraft(ctx context.Context, request content.Request, onPiece func(string)) ([]byte, error) {
	var words []string
	for _, w := range splitWords(request.Brief) {
		words = append(words, w.text)
	}
	brief := strings.Join(words, " ")

	discount := discountBefore.FindStringSubmatch(brief)
	if discount == nil {
		discount = discountAfter.FindStringSubmatch(brief)
	}
	draft := englishDraft
	switch turkish := turkishWords.MatchString(brief); {
	case turkish && discount != nil:
		draft = turkishDiscount
	case turkish:
		draft = turkishDraft
	case discount != nil:
		draft = englishDiscount
	}
	data, err := json.Marshal(draft)
	if err != nil {
		return nil, fmt.Errorf("write the mock draft: %w", err)
	}
	answer := string(data)
	if discount != nil {
		answer = strings.ReplaceAll(answer, "{discount}", discount[1])
	}

	for piece := range strings.SplitAfterSeq(answer, " ") {
		select {
		case <-time.After(mockPause):
			onPiece(piece)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []byte(answer), nil
}
