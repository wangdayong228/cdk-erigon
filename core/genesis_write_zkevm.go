package core

import (
	"fmt"
	"math/big"

	libcommon "github.com/erigontech/erigon-lib/common"
	eridb "github.com/erigontech/erigon/smt/pkg/db"
	"github.com/erigontech/erigon/smt/pkg/smt"
	"github.com/erigontech/erigon/core/types"
	"github.com/erigontech/erigon/params"
	"github.com/erigontech/erigon/zk/zk_config/cfg_allocs"
	"github.com/erigontech/erigon/zk/zk_config/cfg_chain"
	"github.com/erigontech/erigon/zk/zk_config/cfg_dynamic_genesis"
	"github.com/erigontech/erigon/zkevm/hex"
)

func HermezMainnetGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezMainnetChainConfig,
		Timestamp:  1679653163,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez.json"),
	}
}

func HermezMainnetShadowforkGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezMainnetChainConfig,
		Timestamp:  1679653163,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez-shadowfork.json"),
	}
}

func HermezEtrogGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezEtrogChainConfig,
		Timestamp:  1703260380,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez-etrog.json"),
	}
}

func HermezCardonaGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezCardonaChainConfig,
		Timestamp:  1701262224,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez-cardona.json"),
	}
}

func HermezBaliGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezBaliChainConfig,
		Timestamp:  1701336708,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez-bali.json"),
	}
}

func HermezLocalDevnetGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezLocalDevnetChainConfig,
		Timestamp:  1706732232,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez-dev.json"),
	}
}

func HermezESTestGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.HermezESTestChainConfig,
		Timestamp:  1710763452,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/hermez-estest.json"),
	}
}

func XLayerTestnetGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.XLayerTestnetChainConfig,
		Timestamp:  1699369668,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/xlayer-testnet.json"),
	}
}

func XLayerMainnetGenesisBlock() *types.Genesis {
	return &types.Genesis{
		Config:     params.XLayerMainnetChainConfig,
		Timestamp:  1711785755,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      readPrealloc("allocs/xlayer-mainnet.json"),
	}
}

// ProcessAccount stores the account balance, nonce, code, and storage into the
// given sparse Merkle tree, returning the new SMT root.
//
// Exported so that the cmd/read-smt-genesis tool (and any external caller) can
// replay the exact same per-account logic that cdk-erigon uses during its own
// genesis write, ensuring that the tool's root matches cdk-erigon's root.
func ProcessAccount(s *smt.SMT, root *big.Int, a *types.GenesisAccount, addr libcommon.Address) (*big.Int, error) {

	// store the account balance and nonce
	_, err := s.SetAccountState(addr.String(), a.Balance, new(big.Int).SetUint64(a.Nonce))
	if err != nil {
		return nil, err
	}

	if len(a.Code) > 0 {
		xs := hex.EncodeToString(a.Code)
		err = s.SetContractBytecode(addr.String(), xs)
		if err != nil {
			return nil, err
		}
	}

	// parse the storage into map[string]string by splitting the storage hex into two 32 bit values
	sm := make(map[string]string)
	for k, v := range a.Storage {
		sm[k.String()] = v.String()
	}

	// store the account storage
	if len(sm) > 0 {
		_, err = s.SetContractStorage(addr.String(), sm, nil)
		if err != nil {
			return nil, err
		}
	}
	return s.LastRoot(), nil
}

// InitializeSMTFromAllocs builds a fresh sparse Merkle tree from the given
// GenesisAlloc, replaying the same per-account processing order that
// cdk-erigon uses in genesis_write.go. The returned SMT's LastRoot() is
// exactly the SMT root cdk-erigon will commit during its own genesis write,
// which is also the value that zkevm-prover treats as oldStateRoot for
// batch 1.
//
// The tool cmd/read-smt-genesis uses this function to pre-compute the SMT
// genesis root inside the agglayer-contracts container, so it can be written
// to the L1 rollup's batchNumToStateRoot[0] before cdk-erigon even starts.
func InitializeSMTFromAllocs(alloc types.GenesisAlloc) (*smt.SMT, error) {
	sparseDb := eridb.NewMemDb()
	sparseTree := smt.NewSMT(sparseDb, false)

	var ro *big.Int
	keys := SortedAllocKeys(alloc)
	for _, key := range keys {
		addr := libcommon.BytesToAddress([]byte(key))
		account := alloc[addr]
		var err error
		ro, err = ProcessAccount(sparseTree, ro, &account, addr)
		if err != nil {
			return nil, fmt.Errorf("process account %s: %w", addr.Hex(), err)
		}
	}
	return sparseTree, nil
}

func DynamicGenesisBlock(chain string) *types.Genesis {
	return &types.Genesis{
		Config:     cfg_chain.NewDynamicChainConfig(chain),
		Timestamp:  cfg_dynamic_genesis.NewDynamicGenesisConfig(chain).Timestamp,
		GasLimit:   0x0,
		Difficulty: big.NewInt(0x0),
		Alloc:      cfg_allocs.NewDynamicAllocsConfig(chain),
	}
}
