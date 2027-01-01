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

// smsParts returns in how many parts a phone network sends the text. Each part of a split text has a little
// less room, because it also says where it belongs.
func smsParts(text string) int {
	sizes, single, split := gsmSizes(text), 160, 153
	if sizes == nil {
		sizes, single, split = utf16Sizes(text), 70, 67
	}
	total, parts, used := 0, 1, 0
	for _, size := range sizes {
		total += size
		if used+size > split { // a character never continues in the next part
			parts++
			used = 0
		}
		used += size
	}
	if total <= single {
		return 1
	}
	return parts
}

// gsmSizes returns the places that each character takes, or nil if one isn't in the alphabet.
func gsmSizes(text string) []int {
	var sizes []int
	for _, r := range text {
		switch {
		case strings.ContainsRune(gsmOnce, r):
			sizes = append(sizes, 1)
		case strings.ContainsRune(gsmTwice, r):
			sizes = append(sizes, 2)
		default:
			return nil
		}
	}
	return sizes
}

func utf16Sizes(text string) []int {
	var sizes []int
	for _, r := range text {
		sizes = append(sizes, utf16.RuneLen(r))
	}
	return sizes
}
