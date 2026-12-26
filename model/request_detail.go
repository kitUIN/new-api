package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type RequestDetail struct {
	Id              int    `json:"id" gorm:"primaryKey"`
	RequestId       string `json:"request_id" gorm:"index;size:64"`
	UserId          int    `json:"user_id" gorm:"index"`
	CreatedAt       int64  `json:"created_at" gorm:"bigint;index:idx_request_detail_created_at"`
	BodyBlob        string `json:"-" gorm:"size:110;default:''"`
	BodyBytes       int64  `json:"-" gorm:"default:0"`
	RequestHeaders  string `json:"request_headers,omitempty" gorm:"type:text"`
	RequestBody     string `json:"request_body,omitempty" gorm:"type:text"`
	ResponseHeaders string `json:"response_headers,omitempty" gorm:"type:text"`
	ResponseBody    string `json:"response_body,omitempty" gorm:"type:text"`
}

type RequestDetailSummary struct {
	Id        int    `json:"id"`
	RequestId string `json:"request_id"`
	UserId    int    `json:"user_id"`
	CreatedAt int64  `json:"created_at"`
}

func RecordRequestDetail(requestId string, userId int, reqHeaders, reqBody, respHeaders, respBody string, failed bool) {
	if !common.ShouldRecordRequestDetail(failed) {
		return
	}

	detail := &RequestDetail{
		RequestId:       requestId,
		UserId:          userId,
		CreatedAt:       time.Now().Unix(),
		RequestHeaders:  reqHeaders,
		RequestBody:     reqBody,
		ResponseHeaders: respHeaders,
		ResponseBody:    respBody,
	}
	if err := detail.storeBodies(false); err != nil {
		common.SysError("store request bodies: " + err.Error())
		return
	}
	result := LOG_DB.Create(detail)
	if result.Error != nil {
		common.SysError(fmt.Sprintf("failed to record request detail: %s", result.Error.Error()))
	}
}

func GetAllRequestDetails(requestId string, userId int, startTimestamp, endTimestamp int64, startIdx, pageSize int) ([]RequestDetailSummary, int64, error) {
	var total int64
	var details []RequestDetailSummary

	tx := LOG_DB.Model(&RequestDetail{})
	if requestId != "" {
		tx = tx.Where("request_id = ?", requestId)
	}
	if userId > 0 {
		tx = tx.Where("user_id = ?", userId)
	}
	if startTimestamp > 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp > 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}

	err := tx.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	err = tx.Select("id, request_id, user_id, created_at").Order("id desc").Offset(startIdx).Limit(pageSize).Find(&details).Error
	return details, total, err
}

func GetUserRequestDetails(userId int, requestId string, startTimestamp, endTimestamp int64, startIdx, pageSize int) ([]RequestDetailSummary, int64, error) {
	var total int64
	var details []RequestDetailSummary

	tx := LOG_DB.Model(&RequestDetail{}).Where("user_id = ?", userId)
	if requestId != "" {
		tx = tx.Where("request_id = ?", requestId)
	}
	if startTimestamp > 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp > 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}

	err := tx.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	err = tx.Select("id, request_id, user_id, created_at").Order("id desc").Offset(startIdx).Limit(pageSize).Find(&details).Error
	return details, total, err
}

func GetRequestDetailById(id int) (*RequestDetail, error) {
	var detail RequestDetail
	err := LOG_DB.First(&detail, id).Error
	if err == nil {
		err = detail.loadBodies()
	}
	return &detail, err
}

func GetUserRequestDetailById(userId, id int) (*RequestDetail, error) {
	var detail RequestDetail
	err := LOG_DB.Where("user_id = ?", userId).First(&detail, id).Error
	if err == nil {
		err = detail.loadBodies()
	}
	detail.RedactSensitiveHeaders()
	return &detail, err
}

func DeleteOldRequestDetail(targetTimestamp int64) (int64, error) {
	return DeleteRequestDetailsBefore(context.Background(), targetTimestamp, 100)
}

func marshalHeaders(headers map[string][]string) string {
	data, err := common.Marshal(headers)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func MarshalHeaders(headers map[string][]string) string {
	return marshalHeaders(headers)
}

func (detail *RequestDetail) RedactSensitiveHeaders() {
	if detail == nil {
		return
	}
	detail.RequestHeaders = RedactSensitiveHeadersJSON(detail.RequestHeaders)
	detail.ResponseHeaders = RedactSensitiveHeadersJSON(detail.ResponseHeaders)
}

func RedactSensitiveHeadersJSON(headersJSON string) string {
	if strings.TrimSpace(headersJSON) == "" {
		return headersJSON
	}
	var headers map[string][]string
	if err := common.Unmarshal([]byte(headersJSON), &headers); err != nil {
		return headersJSON
	}
	for key := range headers {
		if IsSensitiveHeader(key) {
			headers[key] = []string{"[redacted]"}
		}
	}
	return marshalHeaders(headers)
}

func IsSensitiveHeader(key string) bool {
	switch strings.ToLower(key) {
	case "authorization",
		"proxy-authorization",
		"cookie",
		"set-cookie",
		"x-api-key",
		"x-api-token",
		"x-goog-api-key",
		"api-key",
		"api-token",
		"mj-api-secret":
		return true
	default:
		return false
	}
}
