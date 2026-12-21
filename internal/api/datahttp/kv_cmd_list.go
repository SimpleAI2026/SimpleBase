package datahttp

import (
	"context"

	"github.com/linkxzhou/SimpleBase/godatabase/kv"
)

// kvListCommands 是列表命令（LPUSH / LPOP / LRANGE 等）。
var kvListCommands = map[string]kvCmdSpec{
	"LPUSH": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, key string, elems []string) (any, error) {
		return tx.List().PushFront(ctx, key, toBytes(elems)...)
	}),
	"RPUSH": kvKeyTailSpec(true, nil, func(ctx context.Context, tx *kv.Tx, key string, elems []string) (any, error) {
		return tx.List().PushBack(ctx, key, toBytes(elems)...)
	}),
	"LPOP": kvKey1Spec(true, nil, func(ctx context.Context, tx *kv.Tx, key string) (any, error) {
		return kvBytesReply(tx.List().PopFront(ctx, key))
	}),
	"RPOP": kvKey1Spec(true, nil, func(ctx context.Context, tx *kv.Tx, key string) (any, error) {
		return kvBytesReply(tx.List().PopBack(ctx, key))
	}),
	"LRANGE": {
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			if err := kvNeedArgs(argv, 3); err != nil {
				return nil, err
			}
			start, err := kvParseInt(argv[1])
			if err != nil {
				return nil, err
			}
			stop, err := kvParseInt(argv[2])
			if err != nil {
				return nil, err
			}
			key := argv[0]
			return func(ctx context.Context, tx *kv.Tx) (any, error) {
				elems, err := tx.List().Range(ctx, key, start, stop)
				if err != nil {
					return nil, err
				}
				return toStrings(elems), nil
			}, nil
		},
		empty: func(ctx context.Context) (any, error) { return []any{}, nil },
	},
	"LSET": {
		writable: true,
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			if err := kvNeedArgs(argv, 3); err != nil {
				return nil, err
			}
			idx, err := kvParseInt(argv[1])
			if err != nil {
				return nil, err
			}
			key, elem := argv[0], argv[2]
			return func(ctx context.Context, tx *kv.Tx) (any, error) {
				if err := tx.List().Set(ctx, key, idx, []byte(elem)); err != nil {
					return nil, err
				}
				return "OK", nil
			}, nil
		},
	},
	"LTRIM": {
		writable: true,
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			if err := kvNeedArgs(argv, 3); err != nil {
				return nil, err
			}
			start, err := kvParseInt(argv[1])
			if err != nil {
				return nil, err
			}
			stop, err := kvParseInt(argv[2])
			if err != nil {
				return nil, err
			}
			key := argv[0]
			return func(ctx context.Context, tx *kv.Tx) (any, error) {
				if err := tx.List().Trim(ctx, key, start, stop); err != nil {
					return nil, err
				}
				return "OK", nil
			}, nil
		},
	},
	"LLEN": kvKeyLenSpec(kv.TypeList),
}
