// Package input injects key presses (uinput) and reads remote-control devices (evdev).
package input

// Linux input event codes (linux/input-event-codes.h).
const (
	KEY_ESC          = 1
	KEY_1            = 2
	KEY_0            = 11
	KEY_MINUS        = 12
	KEY_EQUAL        = 13
	KEY_BACKSPACE    = 14
	KEY_TAB          = 15
	KEY_Q            = 16
	KEY_LEFTBRACE    = 26
	KEY_RIGHTBRACE   = 27
	KEY_ENTER        = 28
	KEY_A            = 30
	KEY_SEMICOLON    = 39
	KEY_APOSTROPHE   = 40
	KEY_GRAVE        = 41
	KEY_LEFTSHIFT    = 42
	KEY_BACKSLASH    = 43
	KEY_Z            = 44
	KEY_COMMA        = 51
	KEY_DOT          = 52
	KEY_SLASH        = 53
	KEY_SPACE        = 57
	KEY_UP           = 103
	KEY_LEFT         = 105
	KEY_RIGHT        = 106
	KEY_DOWN         = 108
	KEY_MUTE         = 113
	KEY_VOLUMEDOWN   = 114
	KEY_VOLUMEUP     = 115
	KEY_POWER        = 116
	KEY_PAUSE        = 119
	KEY_STOP         = 128
	KEY_MENU         = 139
	KEY_SETUP        = 141
	KEY_BACK         = 158
	KEY_NEXTSONG     = 163
	KEY_PLAYPAUSE    = 164
	KEY_PREVIOUSSONG = 165
	KEY_STOPCD       = 166
	KEY_REWIND       = 168
	KEY_HOMEPAGE     = 172
	KEY_EXIT         = 174
	KEY_PLAY         = 207
	KEY_FASTFORWARD  = 208
	KEY_OK           = 0x160
	KEY_SELECT       = 0x161
	KEY_INFO         = 0x166
	KEY_CONTEXT_MENU = 0x1b6
	KEY_NUMERIC_0    = 0x200
	KEY_NUMERIC_9    = 0x209
	KEY_ROOT_MENU    = 0x26a
)

// Remote actions are the vocabulary shared by CEC, the phone remote and the UI.
// Injected maps an action to the key a focused app (shell, browser, mpv) understands.
var Injected = map[string]int{
	"up": KEY_UP, "down": KEY_DOWN, "left": KEY_LEFT, "right": KEY_RIGHT,
	"ok": KEY_ENTER, "back": KEY_BACK,
	"playpause": KEY_PLAYPAUSE, "play": KEY_PLAY, "pause": KEY_PAUSE, "stop": KEY_STOPCD,
	"rewind": KEY_REWIND, "forward": KEY_FASTFORWARD, "next": KEY_NEXTSONG, "prev": KEY_PREVIOUSSONG,
	"volup": KEY_VOLUMEUP, "voldown": KEY_VOLUMEDOWN, "mute": KEY_MUTE,
	"backspace": KEY_BACKSPACE,
}

// ActionForEvdev maps a key from a remote (CEC rc device, Bluetooth remote) to an action.
func ActionForEvdev(code int) string {
	switch code {
	case KEY_UP:
		return "up"
	case KEY_DOWN:
		return "down"
	case KEY_LEFT:
		return "left"
	case KEY_RIGHT:
		return "right"
	case KEY_OK, KEY_SELECT, KEY_ENTER:
		return "ok"
	case KEY_EXIT, KEY_BACK, KEY_ESC:
		return "back"
	case KEY_ROOT_MENU, KEY_HOMEPAGE, KEY_SETUP:
		return "home"
	case KEY_CONTEXT_MENU, KEY_MENU, KEY_INFO:
		return "menu"
	case KEY_PLAYPAUSE:
		return "playpause"
	case KEY_PLAY:
		return "play"
	case KEY_PAUSE:
		return "pause"
	case KEY_STOP, KEY_STOPCD:
		return "stop"
	case KEY_REWIND:
		return "rewind"
	case KEY_FASTFORWARD:
		return "forward"
	case KEY_NEXTSONG:
		return "next"
	case KEY_PREVIOUSSONG:
		return "prev"
	case KEY_VOLUMEUP:
		return "volup"
	case KEY_VOLUMEDOWN:
		return "voldown"
	case KEY_MUTE:
		return "mute"
	}
	return ""
}

// ActionForCEC maps a CEC "UI command" code (CEC 1.4 table 27) to an action.
func ActionForCEC(code int) string {
	switch code {
	case 0x00:
		return "ok"
	case 0x01:
		return "up"
	case 0x02:
		return "down"
	case 0x03:
		return "left"
	case 0x04:
		return "right"
	case 0x09, 0x0a: // root menu, setup menu
		return "home"
	case 0x0b, 0x0c, 0x35: // contents menu, favorite menu, display info
		return "menu"
	case 0x0d: // exit
		return "back"
	case 0x41:
		return "volup"
	case 0x42:
		return "voldown"
	case 0x43:
		return "mute"
	case 0x44, 0x60:
		return "play"
	case 0x45, 0x64:
		return "stop"
	case 0x46, 0x61:
		return "pause"
	case 0x48:
		return "rewind"
	case 0x49:
		return "forward"
	case 0x4b:
		return "next"
	case 0x4c:
		return "prev"
	}
	return ""
}

type keystroke struct {
	code  int
	shift bool
}

// US layout map for typing text from the phone remote into any app.
func strokeFor(r rune) (keystroke, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return keystroke{letterCode(r), false}, true
	case r >= 'A' && r <= 'Z':
		return keystroke{letterCode(r - 'A' + 'a'), true}, true
	case r >= '1' && r <= '9':
		return keystroke{KEY_1 + int(r-'1'), false}, true
	case r == '0':
		return keystroke{KEY_0, false}, true
	}
	if k, ok := symbols[r]; ok {
		return k, true
	}
	return keystroke{}, false
}

var qwerty = map[rune]int{}

func init() {
	rows := []struct {
		start int
		keys  string
	}{{KEY_Q, "qwertyuiop"}, {KEY_A, "asdfghjkl"}, {KEY_Z, "zxcvbnm"}}
	for _, row := range rows {
		for i, r := range row.keys {
			qwerty[r] = row.start + i
		}
	}
}

func letterCode(r rune) int { return qwerty[r] }

var symbols = map[rune]keystroke{
	' ': {KEY_SPACE, false}, '\n': {KEY_ENTER, false}, '\t': {KEY_TAB, false},
	'-': {KEY_MINUS, false}, '_': {KEY_MINUS, true}, '=': {KEY_EQUAL, false}, '+': {KEY_EQUAL, true},
	'[': {KEY_LEFTBRACE, false}, '{': {KEY_LEFTBRACE, true}, ']': {KEY_RIGHTBRACE, false}, '}': {KEY_RIGHTBRACE, true},
	';': {KEY_SEMICOLON, false}, ':': {KEY_SEMICOLON, true}, '\'': {KEY_APOSTROPHE, false}, '"': {KEY_APOSTROPHE, true},
	'`': {KEY_GRAVE, false}, '~': {KEY_GRAVE, true}, '\\': {KEY_BACKSLASH, false}, '|': {KEY_BACKSLASH, true},
	',': {KEY_COMMA, false}, '<': {KEY_COMMA, true}, '.': {KEY_DOT, false}, '>': {KEY_DOT, true},
	'/': {KEY_SLASH, false}, '?': {KEY_SLASH, true},
	'!': {KEY_1, true}, '@': {KEY_1 + 1, true}, '#': {KEY_1 + 2, true}, '$': {KEY_1 + 3, true}, '%': {KEY_1 + 4, true},
	'^': {KEY_1 + 5, true}, '&': {KEY_1 + 6, true}, '*': {KEY_1 + 7, true}, '(': {KEY_1 + 8, true}, ')': {KEY_0, true},
}
