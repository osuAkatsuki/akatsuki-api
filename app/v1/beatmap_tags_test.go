package v1

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"gopkg.in/redis.v5"
)

// slowTags is a database that takes a moment to find the only tag.
type slowTags struct{ queries atomic.Int32 }

func (d *slowTags) Connect(context.Context) (driver.Conn, error) { return slowConn{d}, nil }
func (d *slowTags) Driver() driver.Driver                        { return nil }

type slowConn struct{ *slowTags }

func (slowConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not needed") }
func (slowConn) Close() error                        { return nil }
func (slowConn) Begin() (driver.Tx, error)           { return nil, errors.New("not needed") }
func (c slowConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	c.queries.Add(1)
	time.Sleep(200 * time.Millisecond)
	return &oneTag{}, nil
}

type oneTag struct{ read bool }

func (*oneTag) Columns() []string { return []string{"id", "name", "description", "beatmaps"} }
func (*oneTag) Close() error      { return nil }
func (t *oneTag) Next(row []driver.Value) error {
	if t.read {
		return io.EOF
	}
	t.read = true
	copy(row, []driver.Value{int64(7), "skillset/tech", "Hard to read.", int64(12)})
	return nil
}

func TestRequestsAtTheSameTimeCountTagsOnceWithoutRedis(t *testing.T) {
	database := &slowTags{}
	db := sqlx.NewDb(sql.OpenDB(database), "mysql")
	defer db.Close()
	noRedis := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	defer noRedis.Close()

	var requests sync.WaitGroup
	for range 50 {
		requests.Go(func() {
			tags, err := rememberedTagsOfMode(noRedis, db, 0)
			if err != nil || len(tags) != 1 || tags[0].Beatmaps != 12 {
				t.Errorf("got %+v and the error %v", tags, err)
			}
		})
	}
	requests.Wait()
	if queries := database.queries.Load(); queries != 1 {
		t.Errorf("counted the tags %d times", queries)
	}
}
