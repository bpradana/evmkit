package contract

import (
	"context"
	"fmt"
	"iter"
	"reflect"

	"github.com/bpradana/evmkit"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// EventStream decodes logs from an ABI event into T.
type EventStream[T any] struct {
	stream *evmkit.LogStream
	event  abi.Event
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
				data := s.event.Inputs.NonIndexed()
				if len(data) > 0 && err == nil {
					var values []any

					values, err = data.Unpack(l.Data)
					if err == nil {
						err = assignStruct(reflect.ValueOf(&result.Value).Elem(), data, values)
					}
				}

				var indexed abi.Arguments

				for _, arg := range s.event.Inputs {
					if arg.Indexed {
						indexed = append(indexed, arg)
					}
				}

				topics := l.Topics
				if !s.event.Anonymous {
					if len(topics) == 0 || topics[0] != s.event.ID {
						err = fmt.Errorf("contract: unexpected event selector")
					} else {
						topics = topics[1:]
					}
				}

				if err == nil {
					err = abi.ParseTopics(&result.Value, indexed, topics)
				}
			}

			if !yield(result, err) || err != nil {
				return
			}
		}
	}
}
