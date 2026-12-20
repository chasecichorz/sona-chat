package uiterm

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

// MarshalText implements the encoding.TextMarshaler interface for Key
// This allows TOML to serialize Key values as strings
func (i Key) MarshalText() ([]byte, error) {
	if r := rune(i); r >= 0x21 && r <= unicode.MaxASCII && unicode.IsPrint(r) {
		return []byte(string(r)), nil
	}
	return []byte(i.String()), nil
}

// UnmarshalText implements the encoding.TextUnmarshaler interface for Key
// This allows TOML to deserialize strings back into Key values
func (i *Key) UnmarshalText(data []byte) error {
	if r, size := utf8.DecodeRune(data); r != utf8.RuneError && size == len(data) && unicode.IsPrint(r) {
		*i = Key(unicode.ToLower(r))
		return nil
	}
	var err error
	*i, err = KeyString(string(data))
	if err != nil {
		return fmt.Errorf("invalid key %q: %w", data, err)
	}
	return err
}
