package evmkit

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"strconv"
	"sync"
)

type cacheItem struct {
	key   string
	value []byte
}
type lruCache struct {
	mu    sync.Mutex
	items map[string]*list.Element
	order *list.List
}

func newCache() *lruCache {
	return &lruCache{
		items: make(map[string]*list.Element),
		order: list.New(),
	}
}

func (l *lruCache) Get(key string) ([]byte, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	item := l.items[key]
	if item == nil {
		return nil, false
	}

	l.order.MoveToFront(item)

	return bytes.Clone(item.Value.(cacheItem).value), true
}

func (l *lruCache) Set(key string, value []byte) {
	if len(value) > 1<<20 {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if item := l.items[key]; item != nil {
		l.order.MoveToFront(item)
		return
	}

	l.items[key] = l.order.PushFront(cacheItem{
		key,
		bytes.Clone(value),
	})
	if l.order.Len() > 32 {
		old := l.order.Back()
		delete(l.items, old.Value.(cacheItem).key)
		l.order.Remove(old)
	}
}

func cachedReads(next Handler, cache Cache, chainID uint64) Handler {
	prefix := strconv.FormatUint(chainID, 10) + ":"

	return func(ctx context.Context, req *Request) (*Response, error) {
		if req.Method != "eth_getBlockByHash" {
			return next(ctx, req)
		}

		args, err := json.Marshal(req.Params)
		if err != nil {
			return next(ctx, req)
		}

		key := prefix + req.Method + ":" + string(args)
		if data, ok := cache.Get(key); ok {
			return &Response{
				Result: data,
			}, nil
		}

		result, err := next(ctx, req)
		if err == nil && result != nil && result.Err == nil && len(result.Result) > 0 && !bytes.Equal(result.Result, []byte("null")) {
			cache.Set(key, result.Result)
		}

		return result, err
	}
}
