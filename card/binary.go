package card

import (
	"context"

	"github.com/gomaja-labs/go-uicc/apdu"
)

// Preflight the entire range before sending a single UPDATE. A 15-bit
// offset is the largest direct address in TS 102 221 V18.4.0 table 11.10.
func inRange(offset, n int) bool {
	return offset >= 0 && offset <= 0x7fff && n >= 0 && n <= 0x8000-offset
}

// ETSI TS 102 221 V18.4.0 table 10.9. For binary transfers 63Cx
// acknowledges completion after x retries internal to the card. Keep
// this local to these commands because VERIFY PIN uses the same codes.
func binaryAcknowledged(sw apdu.StatusWord) bool {
	_, retried := sw.Retries()
	return sw.Success() || retried
}

// ReadBinary reads exactly size bytes on the basic channel. A pending
// FETCH is reported as *apdu.StatusError even when all bytes were read.
func (s *Session) ReadBinary(ctx context.Context, offset, size int) ([]byte, error) {
	return s.channels[0].ReadBinary(ctx, offset, size)
}

// ReadBinary returns the prefix received before a failure or EOF.
// On 91xx it returns the data and *apdu.StatusError even for the final
// chunk. SW.Length() gives the FETCH length (TS 102 221 V18.4.0 §7.4.2.1).
func (ch *Channel) ReadBinary(ctx context.Context, offset, size int) ([]byte, error) {
	if !inRange(offset, size) {
		return nil, apdu.ErrParameters
	}
	if err := ch.acquire(ctx); err != nil {
		return nil, err
	}
	s := ch.session
	defer s.release()
	chunk := s.opts.ChunkSize
	if chunk == 0 {
		chunk = 256
	}
	data := make([]byte, 0, size)
	for len(data) < size {
		n := min(chunk, size-len(data))
		c, err := apdu.ReadBinary(offset+len(data), n)
		if err != nil {
			return data, err
		}
		c, err = c.WithChannel(ch.number)
		if err != nil {
			return data, err
		}
		r, err := s.exchange(ctx, c)
		if len(r.Data) > n {
			return data, ErrResponse
		}
		data = append(data, r.Data...)
		if err != nil {
			return data, err
		}
		if !binaryAcknowledged(r.SW) || r.SW.SW1() == 0x91 {
			return data, &apdu.StatusError{SW: r.SW}
		}
		if len(r.Data) == 0 {
			return data, ErrResponse
		}
	}
	return data, nil
}

// UpdateBinary writes on the basic channel, returning the confirmed count.
// A pending FETCH is reported as *apdu.StatusError even after a full write.
func (s *Session) UpdateBinary(ctx context.Context, offset int, data []byte) (int, error) {
	return s.channels[0].UpdateBinary(ctx, offset, data)
}

// UpdateBinary reports only acknowledged bytes. An interrupted chunk
// may have reached the card. The session never replays it. A 91xx counts
// the chunk and returns *apdu.StatusError with the pending FETCH length
// (TS 102 221 V18.4.0 §7.4.2.1), including after the final chunk.
func (ch *Channel) UpdateBinary(ctx context.Context, offset int, data []byte) (int, error) {
	if !inRange(offset, len(data)) {
		return 0, apdu.ErrParameters
	}
	if err := ch.acquire(ctx); err != nil {
		return 0, err
	}
	s := ch.session
	defer s.release()
	chunk := s.opts.ChunkSize
	if chunk == 0 || chunk == 256 {
		chunk = 255
	}
	done := 0
	for done < len(data) {
		end := min(done+chunk, len(data))
		c, err := apdu.UpdateBinary(offset+done, data[done:end])
		if err != nil {
			return done, err
		}
		c, err = c.WithChannel(ch.number)
		if err != nil {
			return done, err
		}
		r, err := s.exchange(ctx, c)
		if err != nil {
			return done, err
		}
		if !binaryAcknowledged(r.SW) {
			return done, &apdu.StatusError{SW: r.SW}
		}
		done = end
		if r.SW.SW1() == 0x91 {
			return done, &apdu.StatusError{SW: r.SW}
		}
	}
	return done, nil
}
