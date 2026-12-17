package contract

import (
	"context"
	"fmt"
	"iter"
	"math/big"
	"reflect"

	"github.com/bpradana/evmkit"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// EventStream decodes logs from an ABI event into T.
type EventStream[T any] struct {
	stream *evmkit.LogStream
	event  abi.Event
}

// IndexedTopics encodes alternatives for an indexed event topic. An empty
// slice matches any value at that position.
func IndexedTopics[T any](values []T) ([]common.Hash, error) {
	alternatives := make([]any, len(values))
	for i, value := range values {
		if n, ok := any(value).(*big.Int); ok && n == nil {
			return nil, fmt.Errorf("contract: nil integer topic at index %d", i)
		}

		if r := reflect.ValueOf(value); r.Kind() == reflect.Array && r.Len() > common.HashLength {
			return nil, fmt.Errorf("contract: topic at index %d exceeds %d bytes", i, common.HashLength)
		}

		alternatives[i] = value
	}

	topics, err := abi.MakeTopics(alternatives)
	if err != nil {
		return nil, err
	}

	return topics[0], nil
}

// Events creates a stream with optional alternatives for indexed topics.
func Events[T any](ctx context.Context, c *Contract, name string, topics ...[]common.Hash) (*EventStream[T], error) {
	e, ok := c.abi.Events[name]
	if !ok {
		return nil, fmt.Errorf("contract: event %q absent from ABI", name)
	}

	if reflect.TypeFor[T]().Kind() != reflect.Struct {
		return nil, fmt.Errorf("contract: event target must be a struct")
	}

	if !e.Anonymous {
		topics = append([][]common.Hash{{
			e.ID,
		}}, topics...)
	}

	stream := c.client.Events(ctx, ethereum.FilterQuery{
		Addresses: []common.Address{c.address},
		Topics:    topics,
	})

	return &EventStream[T]{
		stream,
		e,
	}, nil
}

// Event contains decoded fields and raw log metadata.
type Event[T any] struct {
	Value T
	Raw   evmkit.Log
}

// Cursor returns the event's checkpoint.
func (e Event[T]) Cursor() evmkit.Cursor {
	return e.Raw.Cursor()
}

// Removed reports that the event left the canonical chain.
func (e Event[T]) Removed() bool {
	return e.Raw.Removed
}

// From sets the inclusive start of a live stream.
func (s *EventStream[T]) From(n uint64) *EventStream[T] {
	return &EventStream[T]{
		s.stream.From(n),
		s.event,
	}
}

// Resume starts from a saved cursor.
func (s *EventStream[T]) Resume(c evmkit.Cursor) *EventStream[T] {
	return &EventStream[T]{
		s.stream.Resume(c),
		s.event,
	}
}

// Unconfirmed returns head events and removal notifications.
func (s *EventStream[T]) Unconfirmed() *EventStream[T] {
	return &EventStream[T]{
		s.stream.Unconfirmed(),
		s.event,
	}
}

// Watch follows live events.
func (s *EventStream[T]) Watch() iter.Seq2[Event[T], error] {
	return s.decode(s.stream.Watch())
}

// Between returns events within an inclusive historical range.
func (s *EventStream[T]) Between(from uint64, to evmkit.BlockRef) iter.Seq2[Event[T], error] {
	return s.decode(s.stream.Between(from, to))
}

func (s *EventStream[T]) decode(logs iter.Seq2[evmkit.Log, error]) iter.Seq2[Event[T], error] {
	return func(yield func(Event[T], error) bool) {
		for l, err := range logs {
			result := Event[T]{
				Raw: l,
			}

			if err == nil {
				result, err = DecodeEvent[T](s.event, l.Log)
			}

			if !yield(result, err) || err != nil {
				return
			}
		}
	}
}

// DecodeEvent decodes an ABI event into a struct and preserves its raw log.
func DecodeEvent[T any](event abi.Event, raw types.Log) (Event[T], error) {
	result := Event[T]{
		Raw: evmkit.Log{
			Log: raw,
		},
	}
	if reflect.TypeFor[T]().Kind() != reflect.Struct {
		return result, fmt.Errorf("contract: event target must be a struct")
	}

	values, err := EventValues(event, result.Raw.Log)
	if err != nil {
		return result, err
	}

	err = assignStruct(reflect.ValueOf(&result.Value).Elem(), event.Inputs, values)

	return result, err
}

// EventValues extracts ABI arguments in declaration order from a raw log.
func EventValues(event abi.Event, log types.Log) ([]any, error) {
	topics := log.Topics
	if !event.Anonymous {
		if len(topics) == 0 || topics[0] != event.ID {
			return nil, fmt.Errorf("contract: unexpected event selector")
		}

		topics = topics[1:]
	}

	data, err := event.Inputs.NonIndexed().Unpack(log.Data)
	if err != nil {
		return nil, err
	}

	if len(topics)+len(data) != len(event.Inputs) {
		return nil, fmt.Errorf("contract: unexpected event argument count")
	}

	values := make([]any, 0, len(event.Inputs))
	for _, arg := range event.Inputs {
		if !arg.Indexed {
			values = append(values, data[0])
			data = data[1:]

			continue
		}

		if len(topics) == 0 {
			return nil, fmt.Errorf("contract: missing indexed event topic")
		}

		if arg.Type.T == abi.TupleTy {
			values = append(values, topics[0])
		} else {
			var parsed = make(map[string]any, 1)
			if err := abi.ParseTopicsIntoMap(parsed, abi.Arguments{arg}, topics[:1]); err != nil {
				return nil, err
			}

			values = append(values, parsed[arg.Name])
		}

		topics = topics[1:]
	}

	return values, nil
}
