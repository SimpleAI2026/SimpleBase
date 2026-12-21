package datahttp

import (
	"context"

	"github.com/linkxzhou/SimpleBase/godatabase/kv"
)

func kvSetReadMultiSpec(op func(context.Context, *kv.SetRepo, []string) ([][]byte, error)) kvCmdSpec {
	return kvMultiKeySpec([]any{}, func(ctx context.Context, tx *kv.Tx, keys []string) (any, error) {
		elems, err := op(ctx, tx.Set(), keys)
		if err != nil {
			return nil, err
		}
		return toStrings(elems), nil
	})
}

// kvSetCommands 是集合命令（SADD / SMEMBERS / SUNION 系列）。
var kvSetCommands = map[string]kvCmdSpec{
	"SADD": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, key string, elems []string) (any, error) {
		return tx.Set().Add(ctx, key, toBytes(elems)...)
	}),
	"SREM": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, key string, elems []string) (any, error) {
		return tx.Set().Delete(ctx, key, toBytes(elems)...)
	}),
	"SISMEMBER": kvKey2Spec(false, 0, func(ctx context.Context, tx *kv.Tx, key, elem string) (any, error) {
		ok, err := tx.Set().IsMember(ctx, key, []byte(elem))
		if err != nil {
			return nil, err
		}
		return kvBoolInt(ok), nil
	}),
	"SMEMBERS": kvKey1Spec(false, []any{}, func(ctx context.Context, tx *kv.Tx, key string) (any, error) {
		elems, err := tx.Set().Members(ctx, key)
		if err != nil {
			return nil, err
		}
		return toStrings(elems), nil
	}),
	"SPOP": kvKey1Spec(true, nil, func(ctx context.Context, tx *kv.Tx, key string) (any, error) {
		return kvBytesReply(tx.Set().Pop(ctx, key))
	}),
	"SCARD": kvKeyLenSpec(kv.TypeSet),
	"SUNION": kvSetReadMultiSpec(func(ctx context.Context, s *kv.SetRepo, keys []string) ([][]byte, error) {
		return s.Union(ctx, keys...)
	}),
	"SINTER": kvSetReadMultiSpec(func(ctx context.Context, s *kv.SetRepo, keys []string) ([][]byte, error) {
		return s.Inter(ctx, keys...)
	}),
	"SDIFF": kvSetReadMultiSpec(func(ctx context.Context, s *kv.SetRepo, keys []string) ([][]byte, error) { return s.Diff(ctx, keys...) }),
	"SUNIONSTORE": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, dest string, keys []string) (any, error) {
		return tx.Set().UnionStore(ctx, dest, keys...)
	}),
	"SINTERSTORE": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, dest string, keys []string) (any, error) {
		return tx.Set().InterStore(ctx, dest, keys...)
	}),
	"SDIFFSTORE": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, dest string, keys []string) (any, error) {
		return tx.Set().DiffStore(ctx, dest, keys...)
	}),
}
