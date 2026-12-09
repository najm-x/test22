package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
)

func main() {
	address := ""
	if len(os.Args) > 1 {
		address = os.Args[1]
	} else {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		address = hex.EncodeToString(b) + "@catchmail.io"
	}
	fmt.Println("Mailbox:", address, "(waiting up to 30s)")

	u, err := NewClient().GetVerifyURL(context.Background(), address)
	switch {
	case errors.Is(err, ErrTimeout):
		fmt.Fprintln(os.Stderr, "no message received:", err)
		os.Exit(2)
	case errors.Is(err, ErrURLNotFound):
		fmt.Fprintln(os.Stderr, "message received but no verify url:", err)
		os.Exit(3)
	case err != nil:
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Println(u)
}
