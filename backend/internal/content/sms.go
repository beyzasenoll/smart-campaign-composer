package content

import (
	"strings"
	"unicode/utf16"
)

// The alphabet in which an SMS has 160 characters (GSM 03.38). One other character, such as "ş", makes the
// phone network use UTF-16 for the whole text, which leaves room for 70.
const (
	gsmOnce  = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsmTwice = "\f^{}\\[~]|€"
)

// gsmSizes has the places that each character of the alphabet takes, and 0 for all others.
var gsmSizes = func() (sizes ['€' + 1]int) {
	for _, r := range gsmOnce {
		sizes[r] = 1
	}
	for _, r := range gsmTwice {
		sizes[r] = 2
	}
	return sizes
}()

func gsmSize(r rune) int {
	if int(r) >= len(gsmSizes) {
		return 0
	}
	return gsmSizes[r]
}

// smsParts returns in how many parts a phone network sends the text. Each part of a split text has a little
// less room, because it also says where it belongs.
func smsParts(text string) int {
	size, single, split := gsmSize, 160, 153
	if strings.ContainsFunc(text, func(r rune) bool { return gsmSize(r) == 0 }) {
		size, single, split = utf16.RuneLen, 70, 67
	}
	total, parts, used := 0, 1, 0
	for _, r := range text {
		places := size(r)
		total += places
		if used+places > split { // a character never continues in the next part
			parts++
			used = 0
		}
		used += places
	}
	if total <= single {
		return 1
	}
	return parts
}
