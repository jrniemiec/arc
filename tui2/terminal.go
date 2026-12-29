package tui2

import (
	"fmt"
	"os"
)

// Terminal identifies the host terminal emulator.
type Terminal int

const (
	TermUnknown   Terminal = iota
	TermITerm2             // iTerm2 on macOS
	TermApple              // macOS Terminal.app
	TermKitty              // Kitty terminal
	TermVSCode             // VS Code integrated terminal
	TermAlacritty          // Alacritty
	TermWezTerm            // WezTerm
)

// ActiveTerminal is detected once at startup by DetectTerminal.
var ActiveTerminal = TermUnknown

// DetectTerminal identifies the running terminal from environment variables
// and sets ActiveTerminal.
func DetectTerminal() {
	switch {
	case os.Getenv("TERM_PROGRAM") == "iTerm.app":
		ActiveTerminal = TermITerm2
	case os.Getenv("TERM_PROGRAM") == "Apple_Terminal":
		ActiveTerminal = TermApple
	case os.Getenv("KITTY_WINDOW_ID") != "":
		ActiveTerminal = TermKitty
	case os.Getenv("TERM_PROGRAM") == "vscode":
		ActiveTerminal = TermVSCode
	case os.Getenv("ALACRITTY_SOCKET") != "" || os.Getenv("ALACRITTY_LOG") != "":
		ActiveTerminal = TermAlacritty
	case os.Getenv("WEZTERM_EXECUTABLE") != "":
		ActiveTerminal = TermWezTerm
	default:
		ActiveTerminal = TermUnknown
	}
}

// AdjustThemeForTerminal overrides theme colors that don't render correctly
// on the active terminal. Called after ApplyTheme().
func AdjustThemeForTerminal() {
	switch ActiveTerminal {
	case TermApple:
		// Terminal.app does not reliably support 24-bit RGB escape sequences.
		// Replace all theme colors with ANSI 256-color palette indices.
		switch ActiveTheme.TopBarText {
		case Light.TopBarText:
			ActiveTheme.TopBarText = Color("55") // dark purple
			ActiveTheme.TabActive = Color("55")
			ActiveTheme.TabInactive = Color("245")
			ActiveTheme.NavText = Color("235") // near-black
			ActiveTheme.NavGroup = Color("24") // dark blue
			ActiveTheme.NavDimmed = Color("245")
			ActiveTheme.NavMark = Color("28") // dark green
			ActiveTheme.ContentTitle = Color("55")
			ActiveTheme.ContentText = Color("235")
			ActiveTheme.ContentDimmed = Color("245")
			ActiveTheme.ContentTabActive = Color("235")
			ActiveTheme.ContentTabInactive = Color("245")
			ActiveTheme.InputPrompt = Color("24")
			ActiveTheme.InputText = Color("235")
			ActiveTheme.StatusText = Color("245")
			ActiveTheme.Spinner = Color("31") // dark cyan
			ActiveTheme.Accent = Color("31")
			ActiveTheme.BoxBorder = Color("31")
			ActiveTheme.Dimmed = Color("245")
			ActiveTheme.FocusMark = Color("55") // dark purple
			ActiveTheme.CursorBg = Color("55")
			ActiveTheme.CursorFg = Color("255")      // white
			ActiveTheme.StatusError = Color("160")   // red
			ActiveTheme.Favorite = Color("136")      // dark goldenrod
			ActiveTheme.Pinned = Color("55")         // dark purple
			ActiveTheme.StreamingText = Color("31")  // dark cyan
			ActiveTheme.ChatUser = Color("28")       // dark green
			ActiveTheme.ChatAssistant = Color("235") // near-black
			ActiveTheme.ChatHeader = Color("24")     // dark blue
			ActiveTheme.ChatQuote = Color("245")     // gray
			ActiveTheme.ChatCode = Color("94")       // dark amber
		default: // Nord
			ActiveTheme.TopBarText = Color("183") // light purple
			ActiveTheme.TabActive = Color("183")
			ActiveTheme.TabInactive = Color("241")
			ActiveTheme.NavText = Color("253")  // soft white
			ActiveTheme.NavGroup = Color("110") // steel blue
			ActiveTheme.NavDimmed = Color("241")
			ActiveTheme.NavMark = Color("114") // green
			ActiveTheme.ContentTitle = Color("183")
			ActiveTheme.ContentText = Color("253")
			ActiveTheme.ContentDimmed = Color("241")
			ActiveTheme.ContentTabActive = Color("253")
			ActiveTheme.ContentTabInactive = Color("241")
			ActiveTheme.InputPrompt = Color("110")
			ActiveTheme.InputText = Color("253")
			ActiveTheme.StatusText = Color("241")
			ActiveTheme.Spinner = Color("116") // light cyan
			ActiveTheme.Accent = Color("116")
			ActiveTheme.BoxBorder = Color("116")
			ActiveTheme.Dimmed = Color("241")
			ActiveTheme.FocusMark = Color("220") // gold
			ActiveTheme.CursorBg = Color("220")
			ActiveTheme.CursorFg = Color("16")       // black
			ActiveTheme.StatusError = Color("167")   // red
			ActiveTheme.Favorite = Color("214")      // amber
			ActiveTheme.Pinned = Color("183")        // light purple
			ActiveTheme.StreamingText = Color("116") // light cyan
			ActiveTheme.ChatUser = Color("108")      // green
			ActiveTheme.ChatAssistant = Color("253") // soft white
			ActiveTheme.ChatHeader = Color("116")    // light cyan
			ActiveTheme.ChatQuote = Color("241")     // mid-gray
			ActiveTheme.ChatCode = Color("222")      // yellow
		}
	}
}

// TerminalName returns a human-readable name for the active terminal.
func TerminalName() string {
	switch ActiveTerminal {
	case TermITerm2:
		return "iTerm2"
	case TermApple:
		return "Terminal.app"
	case TermKitty:
		return "Kitty"
	case TermVSCode:
		return "VS Code"
	case TermAlacritty:
		return "Alacritty"
	case TermWezTerm:
		return "WezTerm"
	default:
		return "unknown"
	}
}

// SetupTerminal runs before p.Run; the cleanup it returns runs after. It saves
// the terminal's window title (XTWINOPS push) so the cleanup can restore it:
// the View sets its own title, and v2 blanks it on exit. Both writes happen
// outside the renderer's lifetime, so they cannot race it. Terminals without
// the title stack ignore them.
//
// v1 also enabled iTerm2's alternate scroll mode and downgraded mouse
// tracking here; under v2 the View declares the mouse mode and both are gone.
func SetupTerminal() func() {
	fmt.Fprint(os.Stdout, pushTitle)
	return func() { fmt.Fprint(os.Stdout, popTitle) }
}

const (
	pushTitle = "\x1b[22;0t" // save icon and window title
	popTitle  = "\x1b[23;0t" // restore them
)
