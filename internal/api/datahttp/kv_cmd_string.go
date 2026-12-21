package datahttp

import (
	"context"

	"github.com/linkxzhou/SimpleBase/godatabase/kv"
)

func kvMultiKeySpec(empty any, fn func(ctx context.Context, tx *kv.Tx, keys []string) (any, error)) kvCmdSpec {
	return kvCmdSpec{
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			if err := kvNeedAtLeast(argv, 1); err != nil {
				return nil, err
			}
			keys := append([]string(nil), argv...)
			return func(ctx context.Context, tx *kv.Tx) (any, error) { return fn(ctx, tx, keys) }, nil
		},
		empty: func(context.Context) (any, error) { return empty, nil },
	}
}

func kvStrIncrSpec(parseDelta func([]string) (int64, error)) kvCmdSpec {
	return kvCmdSpec{
		writable: true,
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			delta, err := parseDelta(argv)
			if err != nil {
				return nil, err
			}
			key := argv[0]
			return func(ctx context.Context, tx *kv.Tx) (any, error) { return tx.Str().Incr(ctx, key, delta) }, nil
		},
	}
}

// kvStringCommands 是字符串命令（GET / SET / MGET / INCR 系列）。
var kvStringCommands = map[string]kvCmdSpec{
	"GET": kvKey1Spec(false, nil, func(ctx context.Context, tx *kv.Tx, key string) (any, error) {
		return kvBytesReply(tx.Str().Get(ctx, key))
	}),
	"SET": {
		writable: true,
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			opts, key, value, err := parseSetArgs(argv)
			if err != nil {
				return nil, err
			}
			return func(ctx context.Context, tx *kv.Tx) (any, error) {
				res, err := tx.Str().SetWith(ctx, key, []byte(value), *opts)
				if err != nil {
					return nil, err
				}
				if opts.Get {
					if res.Old == nil {
						return nil, nil
					}
					return string(res.Old), nil
				}
				if !res.Set {
					return nil, nil // NX/XX 不满足：null
				}
				return "OK", nil
			}, nil
		},
	},
	"SETNX": kvKey2Spec(true, nil, func(ctx context.Context, tx *kv.Tx, key, value string) (any, error) {
		res, err := tx.Str().SetWith(ctx, key, []byte(value), kv.SetOptions{NX: true})
		if err != nil {
			return nil, err
		}
		return kvBoolInt(res.Set), nil
	}),
	"GETSET": kvKey2Spec(true, nil, func(ctx context.Context, tx *kv.Tx, key, value string) (any, error) {
		res, err := tx.Str().SetWith(ctx, key, []byte(value), kv.SetOptions{Get: true})
		if err != nil {
			return nil, err
		}
		if res.Old == nil {
			return nil, nil
		}
		return string(res.Old), nil
	}),
	"MGET": kvMultiKeySpec([]any{}, func(ctx context.Context, tx *kv.Tx, keys []string) (any, error) {
		vals, _, err := tx.Str().GetMany(ctx, keys...)
		return kvOptBytesReply(vals, err)
	}),
	"MSET": {
		writable: true,
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			if len(argv) == 0 || len(argv)%2 != 0 {
				return nil, kvArgErr("wrong number of arguments")
			}
			items := make(map[string][]byte, len(argv)/2)
			for i := 0; i < len(argv); i += 2 {
				items[argv[i]] = []byte(argv[i+1])
			}
			return func(ctx context.Context, tx *kv.Tx) (any, error) {
				if err := tx.Str().SetMany(ctx, items); err != nil {
					return nil, err
				}
				return "OK", nil
			}, nil
		},
	},
	"INCR": kvStrIncrSpec(func(argv []string) (int64, error) { return 1, kvNeedArgs(argv, 1) }),
	"DECR": kvStrIncrSpec(func(argv []string) (int64, error) { return -1, kvNeedArgs(argv, 1) }),
	"INCRBY": kvStrIncrSpec(func(argv []string) (int64, error) {
		if err := kvNeedArgs(argv, 2); err != nil {
			return 0, err
		}
		return kvParseInt(argv[1])
	}),
	"DECRBY": kvStrIncrSpec(func(argv []string) (int64, error) {
		if err := kvNeedArgs(argv, 2); err != nil {
			return 0, err
		}
		n, err := kvParseInt(argv[1])
		return -n, err
	}),
	"INCRBYFLOAT": {
		writable: true,
		parse: func(argv []string) (func(ctx context.Context, tx *kv.Tx) (any, error), error) {
			if err := kvNeedArgs(argv, 2); err != nil {
				return nil, err
			}
			delta, err := kvParseFloat(argv[1])
			if err != nil {
				return nil, err
			}
			key := argv[0]
			return func(ctx context.Context, tx *kv.Tx) (any, error) { return tx.Str().IncrFloat(ctx, key, delta) }, nil
		},
	},
}
