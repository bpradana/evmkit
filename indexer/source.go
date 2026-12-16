package indexer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// ErrFilterCount indicates that registration received multiple filter structs.
var ErrFilterCount = errors.New("indexer: provide at most one event filter")

// Deployment identifies a contract address and its inclusive starting block.
type Deployment struct {
	Address    common.Address
	StartBlock uint64
}

// Handler receives the native transaction and the decoded event.
type Handler[T, E any] func(context.Context, T, contract.Event[E]) error

// Subscription binds an ABI event, indexed topic filters and a typed handler.
type Subscription[T any] struct {
	signature  string
	topics     [][]common.Hash
	topicCount int
	anonymous  bool
	dispatch   func(context.Context, T, types.Log) error
	rollback   func(context.Context, T, types.Log) error
	err        error
}

// On binds a typed handler. Filters match indexed arguments in ABI order.
// Nil or empty alternatives are wildcards.
func On[T, E any](event abi.Event, handler Handler[T, E], topics ...[]common.Hash) Subscription[T] {
	s := Subscription[T]{
		signature: event.String(),
		anonymous: event.Anonymous,
	}
	for _, argument := range event.Inputs {
		if argument.Indexed {
			s.topicCount++
		}
	}

	if event.Sig == "" || handler == nil || len(topics) > s.topicCount {
		s.err = errors.New("indexer: missing event or handler, or too many indexed filters")
		return s
	}

	if !event.Anonymous {
		s.topics = append(s.topics, []common.Hash{event.ID})
		s.topicCount++
	}

	for _, alternatives := range topics {
		sorted := slices.Clone(alternatives)
		slices.SortFunc(sorted, func(a, b common.Hash) int {
			return bytes.Compare(a[:], b[:])
		})
		s.topics = append(s.topics, slices.Compact(sorted))
	}

	for len(s.topics) > 0 && len(s.topics[len(s.topics)-1]) == 0 {
		s.topics = s.topics[:len(s.topics)-1]
	}

	s.dispatch = decodeHandler(event, handler)

	return s
}

// WithRollback attaches the typed inverse of an optimistic handler.
func WithRollback[T, E any](subscription Subscription[T], event abi.Event, handler Handler[T, E]) Subscription[T] {
	if handler == nil || event.String() != subscription.signature || event.Anonymous != subscription.anonymous {
		subscription.err = errors.New("indexer: invalid rollback handler")
		return subscription
	}

	subscription.rollback = decodeHandler(event, handler)

	return subscription
}

func decodeHandler[T, E any](event abi.Event, handler Handler[T, E]) func(context.Context, T, types.Log) error {
	return func(ctx context.Context, tx T, log types.Log) error {
		decoded, err := contract.DecodeEvent[E](event, log)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrDecode, err)
		}

		return handler(ctx, tx, decoded)
	}
}

// InvalidSubscription carries a filter construction failure to Register.
func InvalidSubscription[T any](err error) Subscription[T] {
	return Subscription[T]{
		err: err,
	}
}

// Source describes the subscriptions for one contract deployment.
type Source[T any] struct {
	deployment  Deployment
	handlers    []Subscription[T]
	discoveries []discovery[T]
	err         error
}

// Contract registers a deployment with the supplied subscriptions.
func Contract[T any](deployment Deployment, subscriptions ...Subscription[T]) Source[T] {
	return Source[T]{
		deployment: deployment,
		handlers:   slices.Clone(subscriptions),
	}
}

func (s Subscription[T]) matches(topics []common.Hash) bool {
	return len(topics) == s.topicCount && matchesQuery(s.topics, topics)
}

type discovery[T any] struct {
	match    Subscription[T]
	extract  func(types.Log) (common.Address, error)
	handlers []Subscription[T]
}

// WithDiscovery adds a typed factory address extractor to a source. New
// deployments are included from their creation block, including logs emitted
// before the factory log within that same block.
func WithDiscovery[T, E any](source Source[T], event abi.Event, extract func(contract.Event[E]) (common.Address, error), subscriptions ...Subscription[T]) Source[T] {
	rule := discovery[T]{
		match: On(event, func(context.Context, T, contract.Event[E]) error {
			return nil
		}),
		handlers: slices.Clone(subscriptions),
	}
	if extract == nil || event.Anonymous || len(subscriptions) == 0 {
		rule.match.err = errors.New("indexer: discovery requires a non-anonymous event, an address extractor and subscriptions")
	} else {
		rule.extract = func(log types.Log) (common.Address, error) {
			decoded, err := contract.DecodeEvent[E](event, log)
			if err != nil {
				return common.Address{}, errors.Join(ErrDecode, err)
			}

			return extract(decoded)
		}
	}

	source.discoveries = append(slices.Clone(source.discoveries), rule)

	return source
}

// InvalidSource carries a discovery construction failure to Register.
func InvalidSource[T any](err error) Source[T] {
	return Source[T]{
		err: err,
	}
}
