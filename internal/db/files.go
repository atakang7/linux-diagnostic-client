package db

import (
	"context"
	"fmt"
	"strings"

	"diagnostic-client/pkg/models"

	"github.com/jackc/pgx/v5"
)

// GetAllFiles retrieves all files from the database
func (db *DB) GetAllFiles(ctx context.Context) ([]models.FileNode, error) {
	query := `
		SELECT 
			path, parent_path, name, is_directory, 
			size, mod_time, is_gzipped, is_scraped
		FROM files 
		ORDER BY path`

	rows, err := db.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query files: %w", err)
	}
	defer rows.Close()

	var files []models.FileNode
	for rows.Next() {
		var f models.FileNode
		err := rows.Scan(
			&f.Path, &f.ParentPath, &f.Name, &f.IsDirectory,
			&f.Size, &f.ModTime, &f.IsGzipped, &f.IsScraped,
		)
		if err != nil {
			return nil, fmt.Errorf("scan file row: %w", err)
		}
		files = append(files, f)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate files: %w", err)
	}
	return files, nil
}

// SaveFiles performs an efficient bulk insert/update of files
func (db *DB) SaveFiles(ctx context.Context, files []models.FileNode) error {
	if len(files) == 0 {
		return nil
	}

	// Build bulk upsert query
	valueStrings := make([]string, 0, len(files))
	valueArgs := make([]interface{}, 0, len(files)*8)

	for i, file := range files {
		valueStrings = append(valueStrings, rowPlaceholders(i, 8))
		valueArgs = append(valueArgs,
			file.Path, file.ParentPath, file.Name, file.IsDirectory,
			file.Size, file.ModTime, file.IsGzipped, file.IsScraped,
		)
	}

	query := fmt.Sprintf(`
		INSERT INTO files (
			path, parent_path, name, is_directory,
			size, mod_time, is_gzipped, is_scraped
		)
		VALUES %s
		ON CONFLICT (path) DO UPDATE SET
			parent_path = EXCLUDED.parent_path,
			name = EXCLUDED.name,
			is_directory = EXCLUDED.is_directory,
			size = EXCLUDED.size,
			mod_time = EXCLUDED.mod_time,
			is_gzipped = EXCLUDED.is_gzipped,
			is_scraped = EXCLUDED.is_scraped`,
		strings.Join(valueStrings, ","))

	_, err := db.pool.Exec(ctx, query, valueArgs...)
	if err != nil {
		return fmt.Errorf("bulk upsert files: %w", err)
	}

	return nil
}

// UpdateFiles performs efficient batch updates
func (db *DB) UpdateFiles(ctx context.Context, files []models.FileNode) error {
	if len(files) == 0 {
		return nil
	}

	batch := &pgx.Batch{}

	const updateQuery = `
		UPDATE files SET
			parent_path = $2,
			name = $3,
			is_directory = $4,
			size = $5,
			mod_time = $6,
			is_gzipped = $7,
			is_scraped = $8
		WHERE path = $1`

	for _, file := range files {
		batch.Queue(updateQuery,
			file.Path, file.ParentPath, file.Name, file.IsDirectory,
			file.Size, file.ModTime, file.IsGzipped, file.IsScraped,
		)
	}

	br := db.pool.SendBatch(ctx, batch)
	defer br.Close()

	for i := 0; i < len(files); i++ {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("batch update file %s: %w", files[i].Path, err)
		}
	}

	return nil
}

// DeleteFiles performs an efficient bulk delete
func (db *DB) DeleteFiles(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}

	args := make([]interface{}, len(paths))
	placeholders := make([]string, len(paths))

	for i, path := range paths {
		args[i] = path
		placeholders[i] = fmt.Sprintf("$%d", i+1)
	}

	query := fmt.Sprintf(`
		DELETE FROM files 
		WHERE path IN (%s)`,
		strings.Join(placeholders, ","))

	_, err := db.pool.Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("bulk delete files: %w", err)
	}

	return nil
}

func (db *DB) GetFileTree(ctx context.Context, path string, depth int) ([]models.FileNode, error) {
	if path == "/" {
		query := `
            WITH RECURSIVE tree AS (
                -- Base case: files with no parent or root-level files
                SELECT f.*, 1 as level
                FROM files f
                WHERE parent_path = '/' 
                   OR parent_path = ''
                   OR parent_path IS NULL

                UNION ALL

                -- Recursive case: children of directories
                SELECT f.*, t.level + 1
                FROM files f
                JOIN tree t ON f.parent_path = t.path
                WHERE t.is_directory 
                  AND t.level < $1
            )
            SELECT 
                path, parent_path, name, is_directory, 
                size, mod_time, is_gzipped, is_scraped
            FROM tree
            ORDER BY 
                CASE WHEN parent_path = '/' OR parent_path = '' OR parent_path IS NULL 
                     THEN 0 ELSE 1 END,
                parent_path,
                CASE WHEN is_directory THEN 0 ELSE 1 END,
                name;
        `

		rows, err := db.pool.Query(ctx, query, depth)
		if err != nil {
			return nil, fmt.Errorf("query root files: %w", err)
		}
		defer rows.Close()

		return scanFileNodes(rows)
	}

	query := `
        WITH RECURSIVE tree AS (
            -- Base case: get the parent directory first
            SELECT f.*, 0 as level
            FROM files f
            WHERE path = $1

            UNION ALL

            -- Get direct children of the specified path
            SELECT f.*, 1 as level
            FROM files f
            WHERE f.parent_path = $1

            UNION ALL

            -- Recursive case: get children of directories
            SELECT f.*, t.level + 1
            FROM files f
            JOIN tree t ON f.parent_path = t.path
            WHERE t.is_directory 
              AND t.level < $2
              AND t.level > 0
        )
        SELECT DISTINCT ON (path)
            path, parent_path, name, is_directory,
            size, mod_time, is_gzipped, is_scraped
        FROM tree
        ORDER BY
            path, level,
            parent_path,
            CASE WHEN is_directory THEN 0 ELSE 1 END,
            name;
    `

	rows, err := db.pool.Query(ctx, query, path, depth)
	if err != nil {
		return nil, fmt.Errorf("query file tree: %w", err)
	}
	defer rows.Close()

	return scanFileNodes(rows)
}

func scanFileNodes(rows pgx.Rows) ([]models.FileNode, error) {
	var files []models.FileNode
	for rows.Next() {
		var f models.FileNode
		err := rows.Scan(
			&f.Path, &f.ParentPath, &f.Name, &f.IsDirectory,
			&f.Size, &f.ModTime, &f.IsGzipped, &f.IsScraped,
		)
		if err != nil {
			return nil, fmt.Errorf("scan file row: %w", err)
		}

		if f.ParentPath == "" {
			f.ParentPath = "/"
		}

		files = append(files, f)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error: %w", err)
	}

	return files, nil
}
