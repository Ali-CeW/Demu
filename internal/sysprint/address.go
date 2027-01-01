package sysprint

import (
	"errors"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	rawPrefix    = "raw:"
	winPrefix    = "win:"
	defaultPort  = 9100
	defaultBaud  = 9600
	maxQueueName = 220
)

// target is a manually added printer: where it is and what it speaks.
type target struct {
	kind  string // "tcp", "win" or "com"
	host  string
	port  int
	queue string
	com   int
	baud  int
	lang  string
	dpi   int // 0 means ask the printer, 203 if it does not tell
}

func (t target) address() string {
	switch t.kind {
	case "tcp":
		return net.JoinHostPort(t.host, strconv.Itoa(t.port))
	case "win":
		return winPrefix + t.queue
	}
	return "COM" + strconv.Itoa(t.com) + ":" + strconv.Itoa(t.baud)
}

// id is stable and holds everything needed to reach the printer again.
func (t target) id() string {
	s := rawPrefix + t.address() + "|" + t.lang
	if t.dpi != 0 {
		s += "@" + strconv.Itoa(t.dpi)
	}
	return s
}

func parseID(id string) (target, error) {
	rest, ok := strings.CutPrefix(id, rawPrefix)
	i := strings.LastIndexByte(rest, '|')
	if !ok || i < 0 {
		return target{}, errors.New("The printer address is not valid")
	}
	return parseTarget(rest[:i], rest[i+1:])
}

func parseTarget(address, language string) (target, error) {
	t, err := parseAddress(strings.TrimSpace(address))
	if err != nil {
		return target{}, err
	}
	t.lang, t.dpi, err = parseLanguage(language)
	return t, err
}

var (
	comPattern  = regexp.MustCompile(`^(?i)COM([1-9][0-9]{0,2})(?::([0-9]{1,6}))?$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
	portPattern = regexp.MustCompile(`^[1-9][0-9]{0,4}$`)
	baudRates   = []int{1200, 2400, 4800, 9600, 14400, 19200, 38400, 57600, 115200, 128000, 230400, 256000, 460800, 921600}
)

func parseAddress(s string) (target, error) {
	if len(s) > 4 && strings.EqualFold(s[:4], winPrefix) {
		q := s[4:]
		if len(q) > maxQueueName || strings.TrimSpace(q) != q || strings.ContainsFunc(q, unicode.IsControl) ||
			strings.Contains(q, ",") || !validUTF(q) {
			return target{}, errors.New("The printer queue name is not valid")
		}
		return target{kind: "win", queue: q}, nil
	}
	if m := comPattern.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		t := target{kind: "com", com: n, baud: defaultBaud}
		if m[2] != "" {
			t.baud, _ = strconv.Atoi(m[2])
		}
		if n > 256 || !slices.Contains(baudRates, t.baud) {
			return target{}, errors.New("The serial port is not valid, use for example COM3 or COM3:115200")
		}
		return t, nil
	}
	host, port := s, ""
	switch {
	case strings.HasPrefix(s, "["):
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return target{}, errBadHost()
		}
		host, port = s[1:end], s[end+1:]
		if !strings.Contains(host, ":") || (port != "" && port[0] != ':') {
			return target{}, errBadHost()
		}
		if port != "" {
			if port = port[1:]; port == "" {
				return target{}, errBadHost()
			}
		}
	case strings.Count(s, ":") == 1:
		host, port, _ = strings.Cut(s, ":")
		if port == "" {
			return target{}, errBadHost()
		}
	}
	t := target{kind: "tcp", port: defaultPort}
	if port != "" {
		n, _ := strconv.Atoi(port)
		if !portPattern.MatchString(port) || n > 65535 {
			return target{}, errors.New("The port must be between 1 and 65535")
		}
		t.port = n
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
			return target{}, errBadHost()
		}
		t.host = ip.String()
		return t, nil
	}
	// A last label made of digits or hex is a mistyped or disguised number.
	last := host[strings.LastIndexByte(host, '.')+1:]
	if len(host) > 253 || !hostPattern.MatchString(host) || numeric(last) {
		return target{}, errBadHost()
	}
	t.host = strings.ToLower(host)
	return t, nil
}

func errBadHost() error {
	return errors.New("The printer address is not valid, use an IP address, a host name, win:queue or COM3")
}

func validUTF(s string) bool { return strings.ToValidUTF8(s, "") == s }

func numeric(s string) bool {
	_, err := strconv.ParseUint(s, 0, 64)
	_, dec := strconv.ParseUint(s, 10, 64)
	return err == nil || dec == nil
}

// parseLanguage reads "zpl", "zpl@300", "auto"...
func parseLanguage(s string) (lang string, dpi int, err error) {
	name, res, has := strings.Cut(strings.ToLower(strings.TrimSpace(s)), "@")
	switch name {
	case "", langAuto:
		lang = langAuto
	case langZPL, "zpl2", "zplii":
		lang = langZPL
	case langTSPL, "tspl2":
		lang = langTSPL
	case langEPL, "epl2":
		lang = langEPL
	case langESCPOS, "esc/pos", "esc-pos":
		lang = langESCPOS
	case langCPCL:
		lang = langCPCL
	default:
		return "", 0, errors.New("Unknown printer language")
	}
	if has {
		switch res {
		case "203":
			dpi = 203
		case "300":
			dpi = 300
		case "600":
			dpi = 600
		default:
			return "", 0, errors.New("The resolution must be 203, 300 or 600 dpi")
		}
	}
	return lang, dpi, nil
}
