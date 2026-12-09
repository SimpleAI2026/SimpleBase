// 文件说明：metadata.go — 外部 SQL 数据源基于 information_schema 的最小表/列浏览
package datasource

import (
	"context"
	"errors"
)

// ErrMetadataUnsupported 表示数据源方言不支持元数据浏览。
var ErrMetadataUnsupported = errors.New("datasource: metadata unsupported")

// DataSourceColumn 是一列的公开元数据。
type DataSourceColumn struct {
	Name     string `json:"name"`
	DataType string `json:"data_type"`
}

// DataSourceTable 是一张表及其列。
type DataSourceTable struct {
	Name    string             `json:"name"`
	Columns []DataSourceColumn `json:"columns"`
}

// Metadata 读取当前 Postgres schema 或 MySQL database 的表/列，行数受 DefaultMaxRows 限制。
func (s *Service) Metadata(ctx context.Context, ds DataSource) ([]DataSourceTable, error) {
	var query string
	switch ds.Kind {
	case KindPostgres:
		query = `SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = CURRENT_SCHEMA() ORDER BY table_name, ordinal_position`
	case KindMySQL:
		query = `SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = DATABASE() ORDER BY table_name, ordinal_position`
	default:
		return nil, ErrMetadataUnsupported
	}
	conn, err := s.Dial(ctx, ds)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	queryCtx, cancel := context.WithTimeout(ctx, s.StatementTimeout())
	defer cancel()
	rows, err := conn.QueryContext(queryCtx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byName := map[string]*DataSourceTable{}
	names := make([]string, 0)
	count := 0
	for rows.Next() {
		if count >= DefaultMaxRows {
			break
		}
		var table, column, dataType string
		if err := rows.Scan(&table, &column, &dataType); err != nil {
			return nil, err
		}
		item := byName[table]
		if item == nil {
			item = &DataSourceTable{Name: table, Columns: []DataSourceColumn{}}
			byName[table] = item
			names = append(names, table)
		}
		item.Columns = append(item.Columns, DataSourceColumn{Name: column, DataType: dataType})
		count++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]DataSourceTable, 0, len(names))
	for _, name := range names {
		out = append(out, *byName[name])
	}
	return out, nil
}
