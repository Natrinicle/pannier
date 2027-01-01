package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"pannier.dev/internal/s3"
)

func EncodeCell(snap CellSnapshot) ([]byte, error) {
	return json.Marshal(snap)
}

func DecodeCell(b []byte) (CellSnapshot, error) {
	var snap CellSnapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return CellSnapshot{}, err
	}
	return snap, nil
}

func EncodeBags(idx BagsIndex) ([]byte, error) {
	return json.Marshal(idx)
}

func DecodeBags(b []byte) (BagsIndex, error) {
	var idx BagsIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		return BagsIndex{}, err
	}
	return idx, nil
}

func PutCell(ctx context.Context, st s3.ObjectStore, snap CellSnapshot) (string, error) {
	keys, err := st.List(ctx, RelPrefix)
	if err != nil {
		return "", err
	}
	key := ObjectKey("cell", snap.FiledAt, keys)
	body, err := EncodeCell(snap)
	if err != nil {
		return "", err
	}
	if err := st.Put(ctx, key, bytes.NewReader(body), int64(len(body))); err != nil {
		return "", fmt.Errorf("put cell catalog: %w", err)
	}
	return key, nil
}

func PutBags(ctx context.Context, st s3.ObjectStore, idx BagsIndex) (string, error) {
	keys, err := st.List(ctx, RelPrefix)
	if err != nil {
		return "", err
	}
	key := ObjectKey("bags", idx.FiledAt, keys)
	body, err := EncodeBags(idx)
	if err != nil {
		return "", err
	}
	if err := st.Put(ctx, key, bytes.NewReader(body), int64(len(body))); err != nil {
		return "", fmt.Errorf("put bags catalog: %w", err)
	}
	return key, nil
}
