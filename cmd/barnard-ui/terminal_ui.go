package main

import (
	"errors"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"unicode"

	"github.com/mattn/go-runewidth"
	"github.com/nsf/termbox-go"
)

type TerminalUI struct {
	initialized atomic.Bool
	signals     chan os.Signal
	termination chan os.Signal
	stopSignals chan struct{}
}

var errTerminalInterrupted = errors.New("terminal interface interrupted")

type terminalSignalError struct {
	signal os.Signal
}

func (err *terminalSignalError) Error() string {
	return "interrupted by " + err.signal.String()
}

func new_terminal_ui() (*TerminalUI, error) {
	ui := &TerminalUI{
		signals:     make(chan os.Signal, 1),
		termination: make(chan os.Signal, 1),
		stopSignals: make(chan struct{}),
	}
	if err := ui.open(); err != nil {
		return nil, err
	}
	signal.Notify(ui.signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for {
			select {
			case receivedSignal := <-ui.signals:
				select {
				case ui.termination <- receivedSignal:
				default:
				}
				if ui.initialized.Load() {
					termbox.Interrupt()
				}
			case <-ui.stopSignals:
				return
			}
		}
	}()
	return ui, nil
}

func (ui *TerminalUI) open() error {
	if ui.initialized.Load() {
		return nil
	}
	if err := termbox.Init(); err != nil {
		return err
	}
	termbox.SetInputMode(termbox.InputEsc)
	ui.initialized.Store(true)
	return nil
}

func (ui *TerminalUI) close() {
	if ui.initialized.Swap(false) {
		termbox.Close()
	}
}

func (ui *TerminalUI) shutdown() {
	signal.Stop(ui.signals)
	close(ui.stopSignals)
	ui.close()
}

func (ui *TerminalUI) take_termination() os.Signal {
	select {
	case receivedSignal := <-ui.termination:
		return receivedSignal
	default:
		return nil
	}
}

func safe_text_rune(value rune) rune {
	if unicode.IsControl(value) || unicode.Is(unicode.Bidi_Control, value) {
		return ' '
	}
	return value
}

func draw_text(x, y int, text string, foreground termbox.Attribute) {
	width, height := termbox.Size()
	if y < 0 || y >= height {
		return
	}
	for _, character := range text {
		if x >= width {
			break
		}
		if x >= 0 {
			character = safe_text_rune(character)
			termbox.SetCell(x, y, character, foreground, termbox.ColorDefault)
		}
		characterWidth := runewidth.RuneWidth(character)
		if characterWidth < 1 {
			characterWidth = 1
		}
		x += characterWidth
	}
}

func wrap_lines(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	result := []string{}
	for _, paragraph := range strings.Split(text, "\n") {
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			result = append(result, "")
			continue
		}
		line := ""
		for _, word := range words {
			for runewidth.StringWidth(word) > width {
				if line != "" {
					result = append(result, line)
					line = ""
				}
				prefix := runewidth.Truncate(word, width, "")
				if prefix == "" {
					prefix = string([]rune(word)[0])
				}
				result = append(result, prefix)
				word = strings.TrimPrefix(word, prefix)
			}
			candidate := word
			if line != "" {
				candidate = line + " " + word
			}
			if runewidth.StringWidth(candidate) > width {
				result = append(result, line)
				line = word
			} else {
				line = candidate
			}
		}
		result = append(result, line)
	}
	return result
}

func begin_screen(instructions string) (int, int) {
	termbox.Clear(termbox.ColorDefault, termbox.ColorDefault)
	width, height := termbox.Size()
	termbox.HideCursor()
	draw_text(0, 0, instructions, termbox.ColorDefault|termbox.AttrBold)
	return width, height
}

func set_cursor(x, y, width, height int) {
	if width < 1 || height < 1 {
		termbox.HideCursor()
		return
	}
	if x < 0 {
		x = 0
	} else if x >= width {
		x = width - 1
	}
	if y < 0 {
		y = 0
	} else if y >= height {
		y = height - 1
	}
	termbox.SetCursor(x, y)
}

// choice_label deliberately leaves selection out of the terminal contents.
// Moving only the hardware cursor lets terminal screen readers announce the
// newly visited item without also announcing the item that lost selection.
func choice_label(label string, _ bool) string {
	return label
}

func (ui *TerminalUI) poll_key() (termbox.Event, error) {
	for {
		event := termbox.PollEvent()
		switch event.Type {
		case termbox.EventKey, termbox.EventResize:
			return event, nil
		case termbox.EventInterrupt:
			select {
			case receivedSignal := <-ui.termination:
				return event, &terminalSignalError{signal: receivedSignal}
			default:
				return event, errTerminalInterrupted
			}
		case termbox.EventError:
			return event, event.Err
		}
	}
}

func (ui *TerminalUI) message(message string) error {
	for {
		width, height := begin_screen("Press Enter or Escape to continue.")
		lines := wrap_lines(message, width)
		for index, line := range lines {
			draw_text(0, index+2, line, termbox.ColorDefault)
		}
		cursorY := 2
		if height <= cursorY {
			cursorY = height - 1
		}
		set_cursor(0, cursorY, width, height)
		if err := termbox.Flush(); err != nil {
			return err
		}
		event, err := ui.poll_key()
		if err != nil {
			return err
		}
		if event.Type == termbox.EventResize {
			continue
		}
		if event.Key == termbox.KeyEnter || event.Key == termbox.KeyEsc || event.Key == termbox.KeyCtrlC {
			return nil
		}
	}
}

func (ui *TerminalUI) confirm(question string) (bool, error) {
	selectedYes := true
	for {
		width, height := begin_screen("Use the arrow keys or Tab to choose. Press Enter to confirm or Escape for no.")
		for index, line := range wrap_lines(question, width) {
			draw_text(0, index+2, line, termbox.ColorDefault)
		}
		optionY := height - 3
		if optionY < 0 {
			optionY = 0
		}
		noY := optionY + 1
		if noY >= height {
			noY = height - 1
		}
		draw_text(0, optionY, choice_label("Yes", selectedYes), termbox.ColorDefault)
		draw_text(0, noY, choice_label("No", !selectedYes), termbox.ColorDefault)
		cursorY := noY
		if selectedYes {
			cursorY = optionY
		}
		set_cursor(0, cursorY, width, height)
		if err := termbox.Flush(); err != nil {
			return false, err
		}
		event, err := ui.poll_key()
		if err != nil {
			return false, err
		}
		if event.Type == termbox.EventResize {
			continue
		}
		switch event.Key {
		case termbox.KeyArrowLeft, termbox.KeyArrowRight, termbox.KeyArrowUp, termbox.KeyArrowDown, termbox.KeyTab:
			selectedYes = !selectedYes
		case termbox.KeyEnter:
			return selectedYes, nil
		case termbox.KeyEsc, termbox.KeyCtrlC:
			return false, nil
		}
	}
}

func visible_input(value []rune, position int, password bool, width int) ([]rune, int) {
	display := append([]rune(nil), value...)
	if password {
		for index := range display {
			display[index] = '*'
		}
	}
	if width < 1 {
		return nil, 0
	}
	start := position
	usedColumns := 0
	for start > 0 {
		characterWidth := runewidth.RuneWidth(display[start-1])
		if characterWidth < 1 {
			characterWidth = 1
		}
		if usedColumns+characterWidth >= width {
			break
		}
		usedColumns += characterWidth
		start--
	}
	end := start
	visibleColumns := 0
	for end < len(display) {
		characterWidth := runewidth.RuneWidth(display[end])
		if characterWidth < 1 {
			characterWidth = 1
		}
		if visibleColumns+characterWidth > width {
			break
		}
		visibleColumns += characterWidth
		end++
	}
	return display[start:end], runewidth.StringWidth(string(display[start:position]))
}

func (ui *TerminalUI) input(instructions, initial string, password bool) (string, bool, error) {
	value := []rune(initial)
	position := len(value)
	for {
		width, height := begin_screen("Type text and press Enter. Press Escape to cancel.")
		for index, line := range wrap_lines(instructions, width) {
			draw_text(0, index+2, line, termbox.ColorDefault)
		}
		inputY := height - 2
		if inputY < 0 {
			inputY = 0
		}
		display, cursorX := visible_input(value, position, password, width)
		draw_text(0, inputY, string(display), termbox.ColorDefault)
		set_cursor(cursorX, inputY, width, height)
		if err := termbox.Flush(); err != nil {
			return "", false, err
		}
		event, err := ui.poll_key()
		if err != nil {
			return "", false, err
		}
		if event.Type == termbox.EventResize {
			continue
		}
		if event.Ch != 0 {
			value = append(value, 0)
			copy(value[position+1:], value[position:])
			value[position] = event.Ch
			position++
			continue
		}
		switch event.Key {
		case termbox.KeyEnter:
			return string(value), false, nil
		case termbox.KeyEsc, termbox.KeyCtrlC:
			return "", true, nil
		case termbox.KeyArrowLeft:
			if position > 0 {
				position--
			}
		case termbox.KeyArrowRight:
			if position < len(value) {
				position++
			}
		case termbox.KeyHome:
			position = 0
		case termbox.KeyEnd:
			position = len(value)
		case termbox.KeyBackspace, termbox.KeyBackspace2:
			if position > 0 {
				value = append(value[:position-1], value[position:]...)
				position--
			}
		case termbox.KeyDelete:
			if position < len(value) {
				value = append(value[:position], value[position+1:]...)
			}
		}
	}
}

func (ui *TerminalUI) menu(options []string) (int, bool, error) {
	if len(options) == 0 {
		return 0, true, nil
	}
	selected := 0
	for {
		width, height := begin_screen("Use Up and Down arrows, then press Enter. Press Escape to go back.")
		draw_text(0, 2, "Please select one", termbox.ColorDefault|termbox.AttrBold)
		firstRow := 4
		if firstRow >= height {
			firstRow = height - 1
			if firstRow < 0 {
				firstRow = 0
			}
		}
		availableRows := height - firstRow
		if availableRows < 1 {
			availableRows = 1
		}
		start := 0
		if selected >= availableRows {
			start = selected - availableRows + 1
		}
		end := start + availableRows
		if end > len(options) {
			end = len(options)
		}
		for index := start; index < end; index++ {
			draw_text(0, firstRow+index-start, choice_label(options[index], index == selected), termbox.ColorDefault)
		}
		set_cursor(0, firstRow+selected-start, width, height)
		if err := termbox.Flush(); err != nil {
			return 0, false, err
		}
		event, err := ui.poll_key()
		if err != nil {
			return 0, false, err
		}
		if event.Type == termbox.EventResize {
			continue
		}
		if event.Ch != 0 {
			wanted := unicode.ToLower(event.Ch)
			for offset := 1; offset <= len(options); offset++ {
				candidate := (selected + offset) % len(options)
				label := []rune(options[candidate])
				if len(label) > 0 && unicode.ToLower(label[0]) == wanted {
					selected = candidate
					break
				}
			}
			continue
		}
		switch event.Key {
		case termbox.KeyArrowUp:
			if selected > 0 {
				selected--
			}
		case termbox.KeyArrowDown, termbox.KeyTab:
			if selected < len(options)-1 {
				selected++
			}
		case termbox.KeyHome:
			selected = 0
		case termbox.KeyEnd:
			selected = len(options) - 1
		case termbox.KeyPgup:
			selected -= availableRows
			if selected < 0 {
				selected = 0
			}
		case termbox.KeyPgdn:
			selected += availableRows
			if selected >= len(options) {
				selected = len(options) - 1
			}
		case termbox.KeyEnter:
			return selected, false, nil
		case termbox.KeyEsc, termbox.KeyCtrlC:
			return 0, true, nil
		}
	}
}
