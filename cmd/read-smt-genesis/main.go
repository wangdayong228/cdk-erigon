// Command read-smt-genesis pre-computes the sparse Merkle tree (SMT) genesis
// root that cdk-erigon will commit when it processes a given dynamic-*-allocs
// JSON file. The output is the SMT LastRoot in 0x-prefixed 32-byte hex form.
//
// The kurtosis-cdk deploy pipeline runs this binary inside the
// agglayer-contracts container BEFORE cdk-erigon starts, and writes the
// resulting root into the L1 rollup's batchNumToStateRoot[0]. When cdk-erigon
// later boots and zkevm-prover generates batch 1's proof, the oldStateRoot
// in the proof equals the L1 init state root, and the L1 verifyBatches call
// no longer reverts with InvalidProof.
//
// The tool imports the exact same core.ProcessAccount and core.SortedAllocKeys
// functions that cdk-erigon's own genesis_write.go uses, so the root is
// guaranteed to match cdk-erigon's runtime value as long as the input alloc
// JSON is the same one cdk-erigon loads at startup.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/erigontech/erigon/core"
	"github.com/erigontech/erigon/core/types"
)

func main() {
	allocPath := flag.String("alloc", "", "path to dynamic-*-allocs.json (GenesisAlloc format)")
	flag.Parse()

	if *allocPath == "" {
		fmt.Fprintln(os.Stderr, "FATAL: --alloc is required")
		os.Exit(1)
	}

	data, err := os.ReadFile(*allocPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: read %s: %v\n", *allocPath, err)
		os.Exit(1)
	}

	var alloc types.GenesisAlloc
	if err := json.Unmarshal(data, &alloc); err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: parse %s: %v\n", *allocPath, err)
		os.Exit(1)
	}

	sparseTree, err := core.InitializeSMTFromAllocs(alloc)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: compute SMT: %v\n", err)
		os.Exit(1)
	}

	root := sparseTree.LastRoot()
	// Always 0x-prefixed, 64 hex chars (32 bytes), matching Solidity bytes32.
	fmt.Printf("0x%064x\n", root)
}
