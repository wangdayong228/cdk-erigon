package stages

import (
	"context"
	"fmt"

	libcommon "github.com/erigontech/erigon-lib/common"
	"github.com/erigontech/erigon-lib/log/v3"
	"github.com/erigontech/erigon/core/rawdb"
	"github.com/erigontech/erigon/core/state"
	accounts2 "github.com/erigontech/erigon/core/types/accounts"
	"github.com/erigontech/erigon/eth/stagedsync"
	"github.com/erigontech/erigon/eth/stagedsync/stages"
	"github.com/erigontech/erigon/zk/datastream/server"
	verifier "github.com/erigontech/erigon/zk/legacy_executor_verifier"
	"github.com/erigontech/erigon/zk/utils"
	"github.com/holiman/uint256"
)

type SequencerBatchStreamWriter struct {
	batchContext   *BatchContext
	batchState     *BatchState
	ctx            context.Context
	logPrefix      string
	legacyVerifier *verifier.LegacyExecutorVerifier
	sdb            *stageDb
	streamServer   server.DataStreamServer
	hasExecutors   bool
}

func newSequencerBatchStreamWriter(batchContext *BatchContext, batchState *BatchState) *SequencerBatchStreamWriter {
	return &SequencerBatchStreamWriter{
		batchContext:   batchContext,
		batchState:     batchState,
		ctx:            batchContext.ctx,
		logPrefix:      batchContext.s.LogPrefix(),
		legacyVerifier: batchContext.cfg.legacyVerifier,
		sdb:            batchContext.sdb,
		streamServer:   batchContext.cfg.dataStreamServer,
		hasExecutors:   batchState.hasExecutorForThisBatch,
	}
}

func (sbc *SequencerBatchStreamWriter) CommitNewUpdates() ([]*verifier.VerifierBundle, *verifier.VerifierBundle, error) {
	verifierBundles, verifierBundleForUnwind := sbc.legacyVerifier.ProcessResultsSequentially(sbc.logPrefix)
	checkedVerifierBundles, err := sbc.writeBlockDetailsToDatastream(verifierBundles)
	return checkedVerifierBundles, verifierBundleForUnwind, err
}

func (sbc *SequencerBatchStreamWriter) writeBlockDetailsToDatastream(verifiedBundles []*verifier.VerifierBundle) ([]*verifier.VerifierBundle, error) {
	var checkedVerifierBundles []*verifier.VerifierBundle = make([]*verifier.VerifierBundle, 0, len(verifiedBundles))

	for _, bundle := range verifiedBundles {
		request := bundle.Request
		response := bundle.Response

		if response.Valid {
			highestClosedBatch, err := sbc.streamServer.GetHighestClosedBatch()
			if err != nil {
				return checkedVerifierBundles, err
			}
			highestStartedBatch, err := sbc.streamServer.GetHighestBatchNumber()
			if err != nil {
				return checkedVerifierBundles, err
			}
			isCurrentBatchHigherThanLastInDatastream := request.BatchNumber > highestStartedBatch
			isLastBatchInDatastremClosed := highestClosedBatch == highestStartedBatch
			if isCurrentBatchHigherThanLastInDatastream && !isLastBatchInDatastremClosed {
				if err := finalizeLastBatchInDatastream(sbc.batchContext, highestStartedBatch, request.GetFirstBlockNumber()-1); err != nil {
					return checkedVerifierBundles, err
				}
			}

			previousBlock, err := rawdb.ReadBlockByNumber(sbc.sdb.tx, request.GetLastBlockNumber()-1)
			if err != nil {
				return checkedVerifierBundles, err
			}
			block, err := rawdb.ReadBlockByNumber(sbc.sdb.tx, request.GetLastBlockNumber())
			if err != nil {
				return checkedVerifierBundles, err
			}
			// all blocks in a request has identical batch number
			// we need only to check the previous block's batch number for i == 0
			previousBlockBatchNumber := request.BatchNumber
			if len(request.BlockNumbers) == 1 {
				var found bool
				previousBlockBatchNumber, found, err = sbc.sdb.hermezDb.HermezDbReader.CheckBatchNoByL2Block(previousBlock.NumberU64())
				if !found || err != nil {
					return checkedVerifierBundles, err
				}
			}

			if err := sbc.streamServer.WriteBlockWithBatchStartToStream(sbc.logPrefix, sbc.sdb.tx, sbc.sdb.hermezDb, request.ForkId, request.BatchNumber, previousBlockBatchNumber, *previousBlock, *block); err != nil {
				return checkedVerifierBundles, err
			}

			// 写入 executor 返回的 LocalExitRoot 到 GER_MANAGER_ADDRESS 的存储槽 1
			if response.ExecutorResponse != nil && len(response.ExecutorResponse.GetNewLocalExitRoot()) > 0 {
				localExitRoot := libcommon.BytesToHash(response.ExecutorResponse.GetNewLocalExitRoot())
				if err := writeLocalExitRootToState(sbc.sdb, request.GetLastBlockNumber(), localExitRoot); err != nil {
					log.Warn("Failed to write LocalExitRoot to state", "blockNumber", request.GetLastBlockNumber(), "err", err)
				} else {
					log.Info("Successfully wrote LocalExitRoot to state", "blockNumber", request.GetLastBlockNumber(), "localExitRoot", localExitRoot)
				}
			}

			if err = stages.SaveStageProgress(sbc.sdb.tx, stages.DataStream, block.NumberU64()); err != nil {
				return checkedVerifierBundles, err
			}
		}

		checkedVerifierBundles = append(checkedVerifierBundles, bundle)

		// just break early if there is an invalid response as we don't want to process the remainder anyway
		if !response.Valid {
			break
		}
	}

	return checkedVerifierBundles, nil
}

func alignExecutionToDatastream(batchContext *BatchContext, lastExecutedBlock uint64, u stagedsync.Unwinder) (bool, error) {
	lastStartedDatastreamBatch, err := batchContext.cfg.dataStreamServer.GetHighestBatchNumber()
	if err != nil {
		return false, err
	}

	lastClosedDatastreamBatch, err := batchContext.cfg.dataStreamServer.GetHighestClosedBatch()
	if err != nil {
		return false, err
	}

	lastDatastreamBlock, err := batchContext.cfg.dataStreamServer.GetHighestBlockNumber()
	if err != nil {
		return false, err
	}

	if lastStartedDatastreamBatch != lastClosedDatastreamBatch {
		if err := finalizeLastBatchInDatastreamIfNotFinalized(batchContext, lastStartedDatastreamBatch, lastDatastreamBlock); err != nil {
			return false, err
		}
	}

	if lastExecutedBlock > lastDatastreamBlock {
		block, err := rawdb.ReadBlockByNumber(batchContext.sdb.tx, lastDatastreamBlock)
		if err != nil {
			return false, err
		}

		log.Warn(fmt.Sprintf("[%s] Unwinding due to a datastream gap", batchContext.s.LogPrefix()), "streamHeight", lastDatastreamBlock, "sequencerHeight", lastExecutedBlock)
		u.UnwindTo(lastDatastreamBlock, stagedsync.BadBlock(block.Hash(), fmt.Errorf("received bad block")))
		return true, nil
	}

	if lastExecutedBlock < lastDatastreamBlock {
		panic(fmt.Errorf("[%s] Datastream is ahead of sequencer. Re-sequencing should have handled this case before even comming to this point", batchContext.s.LogPrefix()))
	}

	return false, nil
}

func finalizeLastBatchInDatastreamIfNotFinalized(batchContext *BatchContext, batchToClose, blockToCloseAt uint64) error {
	isLastEntryBatchEnd, err := batchContext.cfg.dataStreamServer.IsLastEntryBatchEnd()
	if err != nil {
		return err
	}
	if isLastEntryBatchEnd {
		return nil
	}
	log.Warn(fmt.Sprintf("[%s] Last datastream's batch %d was not closed, closing it now...", batchContext.s.LogPrefix(), batchToClose))
	return finalizeLastBatchInDatastream(batchContext, batchToClose, blockToCloseAt)
}

func finalizeLastBatchInDatastream(batchContext *BatchContext, batchToClose, blockToCloseAt uint64) error {
	ler, err := utils.GetBatchLocalExitRootFromSCStorageByBlock(blockToCloseAt, batchContext.sdb.hermezDb.HermezDbReader, batchContext.sdb.tx)
	if err != nil {
		return err
	}
	lastBlock, err := rawdb.ReadBlockByNumber(batchContext.sdb.tx, blockToCloseAt)
	if err != nil {
		return err
	}
	root := lastBlock.Root()
	if err = batchContext.cfg.dataStreamServer.WriteBatchEnd(batchContext.sdb.hermezDb, batchToClose, &root, &ler); err != nil {
		return err
	}
	return nil
}

// writeLocalExitRootToState 将 LocalExitRoot 写入 GER_MANAGER_ADDRESS 的存储槽 1
func writeLocalExitRootToState(sdb *stageDb, blockNumber uint64, localExitRoot libcommon.Hash) error {
	ctx := context.Background()
	logPrefix := "writeLocalExitRootToState"

	// 使用 SMT 来更新状态，确保变更被记录到变更集中
	// 准备账户变更（如果账户不存在则创建）
	accChanges := make(map[libcommon.Address]*accounts2.Account)
	codeChanges := make(map[libcommon.Address]string)
	storageChanges := make(map[libcommon.Address]map[string]string)

	// 检查 GER_MANAGER_ADDRESS 是否存在 - 通过读取账户来判断
	_, err := sdb.stateReader.ReadAccountData(state.GER_MANAGER_ADDRESS)
	if err != nil {
		return err
	}

	// 添加存储变更
	if storageChanges[state.GER_MANAGER_ADDRESS] == nil {
		storageChanges[state.GER_MANAGER_ADDRESS] = make(map[string]string)
	}
	storageChanges[state.GER_MANAGER_ADDRESS][state.GLOBAL_EXIT_ROOT_POS_1.String()] = localExitRoot.String()

	// 使用 SMT 更新状态
	if _, _, err := sdb.smt.SetStorage(ctx, logPrefix, accChanges, codeChanges, storageChanges); err != nil {
		return err
	}

	// 同时使用 PlainStateWriter 写入底层状态
	stateWriter := state.NewPlainStateWriter(sdb.tx, sdb.tx, blockNumber)
	incarnation := uint64(1)
	key := state.GLOBAL_EXIT_ROOT_POS_1
	value := uint256.NewInt(0).SetBytes(localExitRoot.Bytes())
	original := uint256.NewInt(0)

	return stateWriter.WriteAccountStorage(state.GER_MANAGER_ADDRESS, incarnation, &key, original, value)
}
