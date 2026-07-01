package cache

import (
	"bytes"
	"encoding/gob"
)

// encodeGob serializes a CachedResponse to bytes.
func encodeGob(v *CachedResponse) ([]byte, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decodeGob deserializes bytes back into a CachedResponse.
func decodeGob(data []byte, v *CachedResponse) error {
	buf := bytes.NewBuffer(data)
	dec := gob.NewDecoder(buf)
	return dec.Decode(v)
}
