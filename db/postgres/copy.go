package postgres

import (
	"bytes"
	"context"
	"fmt"

	"github.com/rroblf01/foundry/v3/db"
)

// CopyFrom executes a COPY ... FROM STDIN statement and sends data in COPY
// text format. It returns the number of rows reported by the server.
func (p *Pool) CopyFrom(ctx context.Context, statement string, data []byte) (int64, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return 0, err
	}
	affected, err := c.copyFrom(ctx, statement, data)
	p.release(c)
	return affected, err
}

// CopyTo executes a COPY ... TO STDOUT statement and returns the raw COPY text
// stream.
func (p *Pool) CopyTo(ctx context.Context, statement string) ([]byte, error) {
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	data, err := c.copyTo(ctx, statement)
	p.release(c)
	return data, err
}

// CopyFrom is the transaction-bound form of Pool.CopyFrom.
func (t *tx) CopyFrom(ctx context.Context, statement string, data []byte) (int64, error) {
	if t.done {
		return 0, fmt.Errorf("postgres: transaction already finished")
	}
	return t.conn.copyFrom(ctx, statement, data)
}

// CopyTo is the transaction-bound form of Pool.CopyTo.
func (t *tx) CopyTo(ctx context.Context, statement string) ([]byte, error) {
	if t.done {
		return nil, fmt.Errorf("postgres: transaction already finished")
	}
	return t.conn.copyTo(ctx, statement)
}

func (c *conn) copyFrom(ctx context.Context, statement string, data []byte) (int64, error) {
	var affected int64
	err := c.run(ctx, func() error {
		if err := c.writeMessage('Q', cString(statement)); err != nil {
			return err
		}
		started := false
		var serverErr *db.Error
		for {
			messageType, body, err := c.readMessage()
			if err != nil {
				return err
			}
			switch messageType {
			case msgCopyInResponse:
				started = true
				if err := c.writeCopyData(data); err != nil {
					return err
				}
				if err := c.writeMessage(msgCopyDone, nil); err != nil {
					return err
				}
			case msgCommandComplete:
				affected = parseCommandTag(extractCommandTag(body))
			case msgErrorResponse:
				serverErr = parseErrorResponse(body)
			case msgReadyForQuery:
				if len(body) > 0 {
					c.txState = body[0]
				}
				if serverErr != nil {
					return serverErr
				}
				if !started {
					return fmt.Errorf("postgres: COPY FROM did not enter copy mode")
				}
				return nil
			case msgNoticeResponse, msgParameterStatus, msgNotification, msgBackendKeyData:
				// Harmless asynchronous messages.
			default:
				return fmt.Errorf("postgres: unexpected message %q during COPY FROM", messageType)
			}
		}
	})
	return affected, err
}

func (c *conn) writeCopyData(data []byte) error {
	const chunkSize = 32 * 1024
	for len(data) > 0 {
		size := len(data)
		if size > chunkSize {
			size = chunkSize
		}
		if err := c.writeMessage(msgCopyData, data[:size]); err != nil {
			return err
		}
		data = data[size:]
	}
	return nil
}

func (c *conn) copyTo(ctx context.Context, statement string) ([]byte, error) {
	var out bytes.Buffer
	err := c.run(ctx, func() error {
		if err := c.writeMessage('Q', cString(statement)); err != nil {
			return err
		}
		started := false
		var serverErr *db.Error
		for {
			messageType, body, err := c.readMessage()
			if err != nil {
				return err
			}
			switch messageType {
			case msgCopyOutResponse:
				started = true
			case msgCopyData:
				out.Write(body)
			case msgCopyDone:
			case msgCommandComplete:
			case msgErrorResponse:
				serverErr = parseErrorResponse(body)
			case msgReadyForQuery:
				if len(body) > 0 {
					c.txState = body[0]
				}
				if serverErr != nil {
					return serverErr
				}
				if !started {
					return fmt.Errorf("postgres: COPY TO did not enter copy mode")
				}
				return nil
			case msgNoticeResponse, msgParameterStatus, msgNotification, msgBackendKeyData:
			default:
				return fmt.Errorf("postgres: unexpected message %q during COPY TO", messageType)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
