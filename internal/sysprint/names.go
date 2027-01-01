package sysprint

import "strings"

// Words in a printer or driver name that give away what it is.
var (
	virtualWords = []string{"pdf", "xps", "onenote", "fax", "document writer", "image writer", "snagit", "postscript to file", "send to"}
	labelWords   = []string{
		"label", "ql-", "pt-", "td-", "rj-", "dymo", "zebra", "zdesigner", "zpl", "epl", "tsc ", "tspl", "ttp-",
		"xprinter", "xp-4", "xp-3", "xp-d", "rollo", "munbyn", "godex", "citizen cl", "sato ", "honeywell",
		"intermec", "datamax", "bixolon slp", "bixolon xd", "argox", "postek", "gprinter", "hprt", "colorworks",
		"cab ", "toshiba b-", "phomemo", "jadens", "4barcode", "idprt", "nelko", "polono", "barcode", "thermal",
	}
	receiptWords = []string{"epson tm", "tm-t", "tm-m", "pos-58", "pos-80", "pos58", "pos80", "receipt", "esc/pos", "xp-58", "xp-80", "srp-"}
)

func hasAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func isVirtual(name, driver, port string) bool {
	port = strings.ToUpper(port)
	return hasAny(strings.ToLower(name+" | "+driver), virtualWords) ||
		port == "PORTPROMPT:" || port == "FILE:" || port == "NUL:" || port == "SHRFAX:"
}

func isLabelPrinter(name, driver, port string) bool {
	return !isVirtual(name, driver, port) && hasAny(strings.ToLower(name+" | "+driver+" "), labelWords)
}

// guessLanguage is used for Windows queues, which cannot be asked. It returns
// "" when the name does not tell.
func guessLanguage(name, driver string) string {
	s := strings.ToLower(name + " | " + driver + " ")
	switch {
	case hasAny(s, []string{"epl"}):
		return langEPL
	case hasAny(s, []string{"cpcl"}):
		return langCPCL
	case hasAny(s, []string{"zebra", "zdesigner", "zpl"}):
		return langZPL
	case hasAny(s, receiptWords):
		return langESCPOS
	case hasAny(s, []string{"tsc ", "tspl", "ttp-", "xprinter", "xp-4", "xp-3", "4barcode", "gprinter", "munbyn", "idprt"}):
		return langTSPL
	}
	return ""
}
