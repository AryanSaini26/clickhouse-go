package clickhouse

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeduplicationTokenOptions(t *testing.T) {
	t.Run("first insert keeps original token untouched", func(t *testing.T) {
		ctx := Context(context.Background(), WithSettings(Settings{
			"insert_deduplication_token": "tok",
			"max_threads":                4,
		}))
		opts := deduplicationTokenOptions(queryOptions(ctx), 1)
		assert.Equal(t, "tok", opts.settings["insert_deduplication_token"])
		assert.Equal(t, 4, opts.settings["max_threads"])
	})

	t.Run("subsequent inserts derive sequence-scoped tokens without mutating caller settings", func(t *testing.T) {
		origSettings := Settings{
			"insert_deduplication_token": "tok",
			"max_threads":                4,
		}
		ctx := Context(context.Background(), WithSettings(origSettings))

		opts2 := deduplicationTokenOptions(queryOptions(ctx), 2)
		assert.Equal(t, "tok-2", opts2.settings["insert_deduplication_token"])
		assert.Equal(t, 4, opts2.settings["max_threads"])

		opts3 := deduplicationTokenOptions(queryOptions(ctx), 3)
		assert.Equal(t, "tok-3", opts3.settings["insert_deduplication_token"])
		assert.Equal(t, 4, opts3.settings["max_threads"])

		// Original caller map and context settings must remain untouched.
		assert.Equal(t, "tok", origSettings["insert_deduplication_token"])
		assert.Equal(t, "tok", queryOptions(ctx).settings["insert_deduplication_token"])
	})

	t.Run("empty or absent token is left untouched", func(t *testing.T) {
		for _, settings := range []Settings{
			nil,
			{"max_threads": 2},
			{"insert_deduplication_token": ""},
			{"insert_deduplication_token": 123},
		} {
			ctx := Context(context.Background(), WithSettings(settings))
			opts := deduplicationTokenOptions(queryOptions(ctx), 2)
			if settings == nil {
				require.Empty(t, opts.settings)
			} else {
				assert.Equal(t, settings["insert_deduplication_token"], opts.settings["insert_deduplication_token"])
			}
		}
	})
}
