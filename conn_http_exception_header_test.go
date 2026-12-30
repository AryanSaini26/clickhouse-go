package clickhouse

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTPExceptionCodeHeaderOn200(t *testing.T) {
	const errBody = "Code: 395. DB::Exception: Value passed to 'throwIf' function is non-zero: while executing 'FUNCTION throwIf'. (FUNCTION_THROW_IF_VALUE_IS_NON_ZERO) (version 26.11.7.10 (official build))\n"

	t.Run("QueryFormat plain text with and without wait_end_of_query", func(t *testing.T) {
		for _, waitEnd := range []int{0, 1} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-ClickHouse-Progress", `{"read_rows":"100"}`)
				w.Header().Set(exceptionCodeHeader, "395")
				w.Header().Set(exceptionTagHeader, "uzjyjshsrtwhukgz")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(errBody))
			}))
			defer srv.Close()

			h := newTestHTTPConnect(t, srv.URL)
			var relErr error
			ctx := Context(context.Background(), WithSettings(Settings{
				"send_progress_in_http_headers": 1,
				"wait_end_of_query":             waitEnd,
			}))
			rc, err := h.queryFormat(ctx, func(_ nativeTransport, e error) { relErr = e }, "CSV", "SELECT count() FROM numbers(10)")
			require.Nil(t, rc)
			require.Error(t, err)

			var ex *Exception
			require.ErrorAs(t, err, &ex)
			assert.Equal(t, int32(395), ex.Code)
			assert.Equal(t, "DB::Exception", ex.Name)
			assert.Equal(t, "FUNCTION_THROW_IF_VALUE_IS_NON_ZERO", ex.CodeName)
			assert.Contains(t, ex.Message, "Value passed to 'throwIf' function is non-zero")

			var httpErr *HTTPError
			assert.False(t, errors.As(err, &httpErr), "HTTP 200 failure should surface as bare *Exception, not *HTTPError")
			require.Error(t, relErr)
		}
	})

	t.Run("QueryFormat gzip body with leading buffered rows", func(t *testing.T) {
		var compressed bytes.Buffer
		gz := gzip.NewWriter(&compressed)
		// Simulate buffered RowBinary rows written before the exception text.
		_, err := gz.Write(append([]byte{0x01, 0x02, 0x03}, []byte(errBody)...))
		require.NoError(t, err)
		require.NoError(t, gz.Close())

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set(exceptionCodeHeader, "395")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(compressed.Bytes())
		}))
		defer srv.Close()

		h := newTestHTTPConnect(t, srv.URL)
		pool, err := createCompressionPool(&Compression{Method: CompressionGZIP})
		require.NoError(t, err)
		h.compression = CompressionGZIP
		h.compressionPool = pool
		var relErr error
		rc, err := h.queryFormat(context.Background(), func(_ nativeTransport, e error) { relErr = e }, "RowBinary", "SELECT 1")
		require.Nil(t, rc)
		require.Error(t, err)

		var ex *Exception
		require.ErrorAs(t, err, &ex)
		assert.Equal(t, int32(395), ex.Code)
		assert.Equal(t, "FUNCTION_THROW_IF_VALUE_IS_NON_ZERO", ex.CodeName)
		assert.NotContains(t, ex.Message, "\x01\x02\x03")
		assert.Contains(t, ex.Message, "Value passed to 'throwIf' function is non-zero")
		require.Error(t, relErr)
	})

	t.Run("Query and QueryRow return typed Exception instead of decode error", func(t *testing.T) {
		for _, comp := range []CompressionMethod{CompressionNone, CompressionGZIP, CompressionLZ4, CompressionZSTD} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-ClickHouse-Progress", `{"read_rows":"100"}`)
				w.Header().Set(exceptionCodeHeader, "395")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(errBody))
			}))
			defer srv.Close()

			h := newTestHTTPConnect(t, srv.URL)
			h.compression = comp

			rows, err := h.query(context.Background(), func(_ nativeTransport, _ error) {}, "SELECT 1")
			require.Nil(t, rows)
			require.Error(t, err)
			var ex *Exception
			require.ErrorAs(t, err, &ex)
			assert.Equal(t, int32(395), ex.Code)
			assert.Equal(t, "FUNCTION_THROW_IF_VALUE_IS_NON_ZERO", ex.CodeName)
			var httpErr *HTTPError
			assert.False(t, errors.As(err, &httpErr))

			row := h.queryRow(context.Background(), func(_ nativeTransport, _ error) {}, "SELECT 1")
			var v uint64
			err = row.Scan(&v)
			require.Error(t, err)
			ex = nil
			require.ErrorAs(t, err, &ex)
			assert.Equal(t, int32(395), ex.Code)
		}
	})

	t.Run("Exec returns typed Exception on HTTP 200 exception header", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(exceptionCodeHeader, "159")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Code: 159. DB::Exception: Timeout exceeded. (TIMEOUT_EXCEEDED) (version 26.11.7.10)\n"))
		}))
		defer srv.Close()

		h := newTestHTTPConnect(t, srv.URL)
		err := h.exec(context.Background(), "SELECT sleep(3)")
		require.Error(t, err)
		var ex *Exception
		require.ErrorAs(t, err, &ex)
		assert.Equal(t, int32(159), ex.Code)
		assert.Equal(t, "TIMEOUT_EXCEEDED", ex.CodeName)
	})
}
