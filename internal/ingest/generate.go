package ingest

// The fixtures in testdata/books are written by gen/, which lives beside them so the bytes have a readable
// origin. Regenerate with `go generate ./internal/ingest`, then check that the diff is empty: the generator
// sorts its entries and stores the mimetype first, so the same input must give the same files.
//
//go:generate go run ./testdata/gen
