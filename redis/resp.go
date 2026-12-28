package redis

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func appendCommand(buffer *bytes.Buffer, args []any) error {
	if len(args) == 0 {
		return fmt.Errorf("redis: empty command")
	}
	buffer.WriteByte('*')
	buffer.WriteString(strconv.Itoa(len(args)))
	buffer.WriteString("\r\n")
	for _, arg := range args {
		data, err := encodeArgument(arg)
		if err != nil {
			return err
		}
		buffer.WriteByte('$')
		buffer.WriteString(strconv.Itoa(len(data)))
		buffer.WriteString("\r\n")
		buffer.Write(data)
		buffer.WriteString("\r\n")
	}
	return nil
}

func encodeArgument(arg any) ([]byte, error) {
	switch value := arg.(type) {
	case string:
		return []byte(value), nil
	case []byte:
		return value, nil
	case int:
		return []byte(strconv.Itoa(value)), nil
	case int8:
		return []byte(strconv.FormatInt(int64(value), 10)), nil
	case int16:
		return []byte(strconv.FormatInt(int64(value), 10)), nil
	case int32:
		return []byte(strconv.FormatInt(int64(value), 10)), nil
	case int64:
		return []byte(strconv.FormatInt(value, 10)), nil
	case uint:
		return []byte(strconv.FormatUint(uint64(value), 10)), nil
	case uint8:
		return []byte(strconv.FormatUint(uint64(value), 10)), nil
	case uint16:
		return []byte(strconv.FormatUint(uint64(value), 10)), nil
	case uint32:
		return []byte(strconv.FormatUint(uint64(value), 10)), nil
	case uint64:
		return []byte(strconv.FormatUint(value, 10)), nil
	case bool:
		if value {
			return []byte("1"), nil
		}
		return []byte("0"), nil
	default:
		return nil, fmt.Errorf("redis: unsupported argument type %T", arg)
	}
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(line, "\r\n") {
		return "", fmt.Errorf("redis: malformed protocol line")
	}
	return strings.TrimSuffix(line[:len(line)-2], "\r"), nil
}

func readValue(reader *bufio.Reader) (any, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || !strings.HasSuffix(line, "\r\n") {
		return nil, fmt.Errorf("redis: malformed protocol line")
	}
	body := line[1 : len(line)-2]
	switch line[0] {
	case '+':
		return string(body), nil
	case '-':
		return &Error{Message: string(body)}, nil
	case ':':
		value, err := strconv.ParseInt(string(body), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("redis: invalid integer reply %q", body)
		}
		return value, nil
	case '$':
		length, err := strconv.Atoi(string(body))
		if err != nil || length < -1 {
			return nil, fmt.Errorf("redis: invalid bulk length %q", body)
		}
		if length == -1 {
			return nil, nil
		}
		data := make([]byte, length+2)
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		if !bytes.Equal(data[length:], []byte("\r\n")) {
			return nil, fmt.Errorf("redis: invalid bulk terminator")
		}
		return data[:length], nil
	case '*':
		count, err := strconv.Atoi(string(body))
		if err != nil || count < -1 {
			return nil, fmt.Errorf("redis: invalid array length %q", body)
		}
		if count == -1 {
			return nil, nil
		}
		values := make([]any, count)
		for i := range values {
			value, err := readValue(reader)
			if err != nil {
				return nil, err
			}
			values[i] = value
		}
		return values, nil
	default:
		return nil, fmt.Errorf("redis: unknown response prefix %q", line[0])
	}
}

func textValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case []byte:
		return string(typed), nil
	default:
		return "", fmt.Errorf("redis: expected text reply, got %T", value)
	}
}

func bytesValue(value any) ([]byte, error) {
	switch typed := value.(type) {
	case []byte:
		return typed, nil
	case string:
		return []byte(typed), nil
	default:
		return nil, fmt.Errorf("redis: expected bulk reply, got %T", value)
	}
}
