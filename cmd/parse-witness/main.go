package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/erigontech/erigon-lib/common"
	"github.com/erigontech/erigon/smt/pkg/smt"
	"github.com/erigontech/erigon/turbo/trie"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: %s <witness-hex-file>\n", os.Args[0])
		os.Exit(1)
	}

	hexBytes, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "read file: %v\n", err)
		os.Exit(1)
	}

	hexStr := string(bytes.TrimSpace(hexBytes))
	hexStr = string(bytes.TrimPrefix([]byte(hexStr), []byte("0x")))
	witnessBytes, err := hex.DecodeString(hexStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "decode hex: %v\n", err)
		os.Exit(1)
	}

	witness, err := trie.NewWitnessFromReader(bytes.NewReader(witnessBytes), false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse witness: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("witness operators: %d\n", len(witness.Operators))
	for i, op := range witness.Operators {
		fmt.Printf("  op %d: %T\n", i, op)
		if i >= 20 {
			fmt.Println("  ...")
			break
		}
	}

	s, err := smt.BuildSMTFromWitness(witness)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build smt from witness: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("SMT root: %s\n", common.BigToHash(s.LastRoot()).Hex())
}
