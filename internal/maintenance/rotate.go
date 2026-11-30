package maintenance

import (
	"context"
	"database/sql"
	"fmt"

	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/db"
)

type RotationResult struct {
	Hosts       int
	Credentials int
}

type encryptedRow struct {
	id         int64
	password   string
	privateKey string
	passphrase string
}

// RotateMasterKey re-encrypts all credential columns under one exclusive
// SQLite transaction. Any failure rolls back every row.
func RotateMasterKey(ctx context.Context, dbPath string, oldKey, newKey []byte) (RotationResult, error) {
	var result RotationResult
	oldCipher, err := appcrypto.NewAESGCM(oldKey)
	if err != nil {
		return result, fmt.Errorf("invalid old master key: %w", err)
	}
	newCipher, err := appcrypto.NewAESGCM(newKey)
	if err != nil {
		return result, fmt.Errorf("invalid new master key: %w", err)
	}

	database, err := db.Open(dbPath)
	if err != nil {
		return result, err
	}
	defer database.Close()

	conn, err := database.Conn(ctx)
	if err != nil {
		return result, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return result, fmt.Errorf("begin immediate: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()

	hosts, err := readEncryptedRows(ctx, conn, "hosts")
	if err != nil {
		return result, err
	}
	credentials, err := readEncryptedRows(ctx, conn, "credentials")
	if err != nil {
		return result, err
	}

	for _, row := range hosts {
		if err := rotateRow(ctx, conn, "hosts", row, oldCipher, newCipher); err != nil {
			return result, fmt.Errorf("hosts id=%d: %w", row.id, err)
		}
	}
	for _, row := range credentials {
		if err := rotateRow(ctx, conn, "credentials", row, oldCipher, newCipher); err != nil {
			return result, fmt.Errorf("credentials id=%d: %w", row.id, err)
		}
	}

	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return result, fmt.Errorf("commit key rotation: %w", err)
	}
	committed = true
	result.Hosts = len(hosts)
	result.Credentials = len(credentials)
	return result, nil
}

func readEncryptedRows(ctx context.Context, conn *sql.Conn, table string) ([]encryptedRow, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT id, encrypted_password, encrypted_private_key, encrypted_passphrase
		FROM `+table+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]encryptedRow, 0)
	for rows.Next() {
		var row encryptedRow
		if err := rows.Scan(&row.id, &row.password, &row.privateKey, &row.passphrase); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func rotateRow(
	ctx context.Context,
	conn *sql.Conn,
	table string,
	row encryptedRow,
	oldCipher, newCipher *appcrypto.AESGCM,
) error {
	password, err := reencrypt(oldCipher, newCipher, row.password)
	if err != nil {
		return fmt.Errorf("decrypt password: %w", err)
	}
	privateKey, err := reencrypt(oldCipher, newCipher, row.privateKey)
	if err != nil {
		return fmt.Errorf("decrypt private key: %w", err)
	}
	passphrase, err := reencrypt(oldCipher, newCipher, row.passphrase)
	if err != nil {
		return fmt.Errorf("decrypt passphrase: %w", err)
	}
	_, err = conn.ExecContext(ctx, `
		UPDATE `+table+`
		SET encrypted_password = ?, encrypted_private_key = ?, encrypted_passphrase = ?,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`, password, privateKey, passphrase, row.id)
	return err
}

func reencrypt(oldCipher, newCipher *appcrypto.AESGCM, ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	plaintext, err := oldCipher.Decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	return newCipher.Encrypt(plaintext)
}
