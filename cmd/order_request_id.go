package cmd

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
)

const (
	uuidLength           = 16
	uuidVersionIndex     = 6
	uuidVariantIndex     = 8
	uuidVersionMask      = 0x40
	uuidVariantMask      = 0x80
	uuidVersionClearMask = 0x0f
	uuidVariantClearMask = 0x3f
)

func ensureClientRequestID(current string) (string, error) {
	return prepareClientRequestID(current, rand.Reader, os.Stderr)
}

func prepareClientRequestID(current string, random io.Reader, output io.Writer) (string, error) {
	if len(current) > 0 {
		return current, nil
	}
	id, err := generateOrderUUID(random)
	if err != nil {
		return "", err
	}
	if _, err := fmt.Fprintf(output, "Client request ID: %s\n", id); err != nil {
		return "", fmt.Errorf("display client request ID: %w", err)
	}
	return id, nil
}

func generateOrderUUID(random io.Reader) (string, error) {
	var data [uuidLength]byte
	if _, err := io.ReadFull(random, data[:]); err != nil {
		return "", fmt.Errorf("generate client request ID: %w", err)
	}
	data[uuidVersionIndex] = data[uuidVersionIndex]&uuidVersionClearMask | uuidVersionMask
	data[uuidVariantIndex] = data[uuidVariantIndex]&uuidVariantClearMask | uuidVariantMask
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[:4], data[4:6], data[6:8], data[8:10], data[10:]), nil
}
