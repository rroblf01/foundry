package passkeys

import (
	"encoding/binary"
	"errors"
)

// The subset of CBOR (RFC 8949) that WebAuthn uses: integers, byte and text
// strings, arrays, maps and simple values, all with definite lengths.

var errCBOR = errors.New("passkeys: malformed CBOR")

const cborDepth = 8

// decodeCBOR reads one item and returns it with the bytes that follow it.
// Integers are int64, maps are map[any]any keyed by int64 or string.
func decodeCBOR(data []byte, depth int) (any, []byte, error) {
	if len(data) == 0 || depth > cborDepth {
		return nil, nil, errCBOR
	}
	major, info := data[0]>>5, data[0]&0x1f
	data = data[1:]
	var argument uint64
	switch {
	case info < 24:
		argument = uint64(info)
	case info <= 27:
		size := 1 << (info - 24)
		if len(data) < size {
			return nil, nil, errCBOR
		}
		var buffer [8]byte
		copy(buffer[8-size:], data[:size])
		argument, data = binary.BigEndian.Uint64(buffer[:]), data[size:]
	default:
		return nil, nil, errCBOR
	}
	// No item of a valid message is longer than what is left of it.
	if major >= 2 && major <= 5 && argument > uint64(len(data)) {
		return nil, nil, errCBOR
	}
	switch major {
	case 0, 1:
		if argument > 1<<62 {
			return nil, nil, errCBOR
		}
		if major == 1 {
			return -1 - int64(argument), data, nil
		}
		return int64(argument), data, nil
	case 2:
		return data[:argument:argument], data[argument:], nil
	case 3:
		return string(data[:argument]), data[argument:], nil
	case 4:
		var items []any
		for range argument {
			item, rest, err := decodeCBOR(data, depth+1)
			if err != nil {
				return nil, nil, err
			}
			items, data = append(items, item), rest
		}
		return items, data, nil
	case 5:
		entries := make(map[any]any)
		for range argument {
			key, rest, err := decodeCBOR(data, depth+1)
			if err != nil {
				return nil, nil, err
			}
			switch key.(type) {
			case int64, string:
			default:
				return nil, nil, errCBOR
			}
			if _, repeated := entries[key]; repeated {
				return nil, nil, errCBOR
			}
			value, rest, err := decodeCBOR(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			entries[key], data = value, rest
		}
		return entries, data, nil
	case 7:
		switch info {
		case 20, 21:
			return info == 21, data, nil
		case 22, 23:
			return nil, data, nil
		}
	}
	return nil, nil, errCBOR
}
