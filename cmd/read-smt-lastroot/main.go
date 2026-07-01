package main

import (
	"context"
	"fmt"
	"math/big"
	"os"

	"github.com/erigontech/erigon-lib/kv"
	"github.com/erigontech/erigon-lib/kv/mdbx"
	"github.com/erigontech/erigon-lib/log/v3"
	smtdb "github.com/erigontech/erigon/smt/pkg/db"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: %s <path/to/mdbx.dat>\n", os.Args[0])
		os.Exit(1)
	}

	logger := log.New()
	opts := mdbx.NewMDBX(logger).Path(os.Args[1]).Accede().RoTxsLimiter(nil)
	db, err := opts.Open(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "open db: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	tx, err := db.BeginRo(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "begin tx: %v\n", err)
		os.Exit(1)
	}
	defer tx.Rollback()

	// Dump HermezSmtStats
	fmt.Println("=== HermezSmtStats ===")
	c, err := tx.Cursor(kv.TableStats)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cursor TableStats: %v\n", err)
		os.Exit(1)
	}
	defer c.Close()
	for k, v, err := c.First(); k != nil; k, v, err = c.Next() {
		if err != nil {
			fmt.Fprintf(os.Stderr, "iter: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("key=%s value=%s", string(k), string(v))
		if string(k) == smtdb.MetaLastRoot {
			root := new(big.Int)
			root.SetString(string(v), 16)
			fmt.Printf("  => 0x%064x", root)
		}
		fmt.Println()
	}

	// Dump HermezSmtMetadata
	fmt.Println("\n=== HermezSmtMetadata ===")
	cm, err := tx.Cursor(kv.TableMetadata)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cursor TableMetadata: %v\n", err)
		os.Exit(1)
	}
	defer cm.Close()
	for k, v, err := cm.First(); k != nil; k, v, err = cm.Next() {
		if err != nil {
			fmt.Fprintf(os.Stderr, "iter: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("key=%x value=%x\n", k, v)
	}
}
