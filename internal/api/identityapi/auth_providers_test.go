package identityapi

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type emptyRowsConnector struct{}

func (emptyRowsConnector) Connect(context.Context) (driver.Conn, error) { return emptyRowsConn{}, nil }
func (emptyRowsConnector) Driver() driver.Driver                        { return emptyRowsDriver{} }

type emptyRowsDriver struct{}

func (emptyRowsDriver) Open(string) (driver.Conn, error) { return emptyRowsConn{}, nil }

type emptyRowsConn struct{}

func (emptyRowsConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (emptyRowsConn) Close() error                        { return nil }
func (emptyRowsConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (emptyRowsConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return emptyRowsResult{}, nil
}

type emptyRowsResult struct{}

func (emptyRowsResult) Columns() []string         { return []string{"id"} }
func (emptyRowsResult) Close() error              { return nil }
func (emptyRowsResult) Next([]driver.Value) error { return io.EOF }

func TestListMyExternalIdentitiesReturnsEmptyArrayWhenNoneBound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sqlDB := sql.OpenDB(emptyRowsConnector{})
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open stub database: %v", err)
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/users/me/external-identities", nil)
	ctx.Set(currentUserContextKey, model.User{
		ID:   "usr_local",
		Role: authz.PlatformRoleUser,
	})

	New(&stubIdentityHost{TestHost: &apihosttest.TestHost{DB: db}}).ListMyExternalIdentities(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := strings.TrimSpace(recorder.Body.String()); got != "[]" {
		t.Fatalf("body = %q, want []", got)
	}
}
