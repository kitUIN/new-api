package model

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/privateblob"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func blobStore() privateblob.Store { return privateblob.Store{Dir: os.Getenv("PRIVATE_BLOB_DIR")} }
func removeBlob(user int, key string) {
	if err := blobStore().Delete(user, key); err != nil {
		common.SysError("remove private payload: " + err.Error())
	}
}

func putBlob(user int, data []byte, verify bool) (string, error) {
	store := blobStore()
	key, err := store.Put(user, data)
	if err == nil && verify {
		_, err = store.Get(user, key, int64(len(data)))
	}
	return key, err
}

func (m *DrawingMessage) storeInput(verify bool) error {
	if len(m.ImageUrls) == 0 || m.InputBlob != "" || blobStore().Dir == "" {
		return nil
	}
	key, err := putBlob(m.UserId, m.ImageUrls, verify)
	if err != nil {
		return err
	}
	m.InputBytes = int64(len(m.ImageUrls))
	m.InputBlob, m.ImageUrls = key, nil
	return nil
}
func (m *DrawingMessage) loadInput() error {
	if m.InputBlob == "" {
		return nil
	}
	data, err := blobStore().Get(m.UserId, m.InputBlob, m.InputBytes)
	m.ImageUrls = data
	return err
}

// Length prefix keeps binary request bodies intact. No decoded body is exposed
// before the caller's owner-scoped row lookup succeeds.
func (d *RequestDetail) storeBodies(verify bool) error {
	if d.BodyBlob != "" {
		return nil
	}
	size := len(d.RequestBody) + len(d.ResponseBody)
	if limit := common.GetEnvOrDefault("REQUEST_DETAIL_MAX_BYTES", 0); !verify && limit > 0 && size > limit {
		d.RequestBody = fmt.Sprintf("[bodies omitted: %d bytes]", size)
		d.ResponseBody = ""
		size = len(d.RequestBody)
	}
	d.BodyBytes = int64(size)
	if blobStore().Dir == "" || size < 64<<10 {
		return nil
	}
	data := make([]byte, 8, 8+size)
	binary.BigEndian.PutUint64(data, uint64(len(d.RequestBody)))
	data = append(data, d.RequestBody...)
	data = append(data, d.ResponseBody...)
	key, err := putBlob(d.UserId, data, verify)
	if err != nil {
		return err
	}
	d.BodyBlob = key
	d.RequestBody, d.ResponseBody = "", ""
	return nil
}
func (d *RequestDetail) loadBodies() error {
	if d.BodyBlob == "" {
		return nil
	}
	data, err := blobStore().Get(d.UserId, d.BodyBlob, d.BodyBytes+8)
	if err != nil {
		return err
	}
	if len(data) < 8 || binary.BigEndian.Uint64(data) > uint64(len(data)-8) {
		return errors.New("invalid request body lengths")
	}
	n := int(binary.BigEndian.Uint64(data)) + 8
	d.RequestBody, d.ResponseBody = string(data[8:n]), string(data[n:])
	return nil
}

func DeleteRequestDetailsBefore(ctx context.Context, cutoff int64, batch int) (int64, error) {
	return deleteHistory(ctx, cutoff, batch, true)
}

// GORM does not generate DELETE LIMIT on every dialect. Claim a bounded
// set of keys, recheck the cutoff, and release private files after commit.
func deleteHistory(ctx context.Context, cutoff int64, batch int, details bool) (int64, error) {
	return deleteHistoryBy(ctx, "created_at < ?", "created_at, id", cutoff, batch, details)
}
func deleteHistoryBy(ctx context.Context, filter, order string, cutoff int64, batch int, details bool) (int64, error) {
	if batch <= 0 {
		return 0, errors.New("invalid cleanup batch size")
	}
	batch = min(batch, 500)
	var total int64
	for {
		var ids []int
		var refs []RequestDetail
		var removed int64
		err := LOG_DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var row any = &Log{}
			if details {
				row = &RequestDetail{}
			}
			q := tx.Model(row).Where(filter, cutoff).Order(order).Limit(batch).Clauses(clause.Locking{Strength: "UPDATE"})
			if details {
				if err := q.Select("id", "body_blob", "user_id").Find(&refs).Error; err != nil {
					return err
				}
				for _, d := range refs {
					ids = append(ids, d.Id)
				}
			} else if err := q.Pluck("id", &ids).Error; err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			result := tx.Where("id IN ? AND "+filter, ids, cutoff).Delete(row)
			removed = result.RowsAffected
			return result.Error
		})
		if err != nil {
			return total, err
		}
		total += removed
		if removed == int64(len(ids)) {
			for _, d := range refs {
				removeBlob(d.UserId, d.BodyBlob)
			}
		}
		if len(ids) < batch {
			return total, nil
		}
	}
}

// Backfill immutable inputs only. Files are checked before clearing the old
// column. A conditional update handles deletion or another migrating node.
func moveLegacyPayloads(ctx context.Context) error {
	var ids []int64
	db := DB.WithContext(ctx)
	if err := db.Model(&DrawingMessage{}).Where("image_urls IS NOT NULL AND COALESCE(input_blob,'') = ''").Order("id").Limit(8).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		var m DrawingMessage
		if err := db.First(&m, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		if m.InputBlob != "" || len(m.ImageUrls) == 0 {
			continue
		}
		if err := m.storeInput(true); err != nil {
			return err
		}
		res := db.Model(&m).Where("COALESCE(input_blob,'') = ''").Updates(map[string]any{"input_blob": m.InputBlob, "input_bytes": m.InputBytes, "image_urls": nil})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			removeBlob(m.UserId, m.InputBlob)
		}
	}
	db = LOG_DB.WithContext(ctx)
	ids = nil
	if err := db.Model(&RequestDetail{}).Where("(COALESCE(body_bytes,0)=0 OR body_bytes>=65536) AND COALESCE(body_blob,'')='' AND (request_body <> '' OR response_body <> '')").Order("id").Limit(8).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		var d RequestDetail
		if err := db.First(&d, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return err
		}
		if d.BodyBlob != "" {
			continue
		}
		if err := d.storeBodies(true); err != nil {
			return err
		}
		res := db.Model(&d).Where("COALESCE(body_blob,'')=''").Updates(map[string]any{"body_blob": d.BodyBlob, "body_bytes": d.BodyBytes, "request_body": d.RequestBody, "response_body": d.ResponseBody})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			removeBlob(d.UserId, d.BodyBlob)
		}
	}
	return nil
}

func maintainPayloads(ctx context.Context) error {
	if days := common.GetEnvOrDefault("REQUEST_DETAIL_RETENTION_DAYS", 0); days > 0 {
		if _, err := DeleteRequestDetailsBefore(ctx, time.Now().AddDate(0, 0, -days).Unix(), 100); err != nil {
			return err
		}
	}
	if budget := common.GetEnvOrDefault("REQUEST_DETAIL_BUDGET_BYTES", 0); budget > 0 {
		if err := trimDetailBudget(ctx, int64(budget)); err != nil {
			return err
		}
	}
	if blobStore().Dir != "" && common.GetEnvOrDefaultBool("PRIVATE_BLOB_BACKFILL", false) {
		return moveLegacyPayloads(ctx)
	}
	return nil
}

// Count original bytes, not compressed sizes. Walk newest first by primary
// key; a concurrent insert can only defer its own accounting to the next run.
func trimDetailBudget(ctx context.Context, remaining int64) error {
	db := LOG_DB.WithContext(ctx)
	size := "OCTET_LENGTH"
	if db.Dialector.Name() == "sqlite" {
		size = "LENGTH"
	}
	length := func(col string) string {
		if size == "LENGTH" {
			col = "CAST(" + col + " AS BLOB)"
		}
		return "COALESCE(" + size + "(" + col + "),0)"
	}
	selectSize := "id, CASE WHEN body_bytes>0 THEN body_bytes ELSE " + length("request_body") + " + " + length("response_body") + " END AS body_bytes"
	before := 0
	for {
		var rows []RequestDetail
		q := db.Model(&RequestDetail{}).Select(selectSize).Order("id DESC").Limit(500)
		if before > 0 {
			q = q.Where("id < ?", before)
		}
		if err := q.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if r.BodyBytes > remaining {
				_, err := deleteHistoryBy(ctx, "id <= ?", "id", int64(r.Id), 100, true)
				return err
			}
			remaining -= r.BodyBytes
			before = r.Id
		}
		if len(rows) < 500 {
			return nil
		}
	}
}
