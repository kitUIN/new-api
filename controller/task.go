package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func ReconcileTaskSubmission(c *gin.Context) {
	var in struct {
		UpstreamID string `json:"upstream_id"`
		Evidence   string `json:"evidence"`
		Rejected   bool   `json:"rejected"`
	}
	if err := common.DecodeJson(c.Request.Body, &in); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.ReconcileSubmission(c.Request.Context(), c.Param("id"), in.UpstreamID, in.Evidence, c.GetInt("id"), in.Rejected); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func PendingTaskSubmissions(c *gin.Context) {
	rows, err := model.PendingSubmissions(c.Request.Context(), c.Query("after"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

func GetAllTask(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)

	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	// 解析其他查询参数
	queryParams := model.SyncTaskQueryParams{
		Platform:       constant.TaskPlatform(c.Query("platform")),
		TaskID:         c.Query("task_id"),
		Status:         c.Query("status"),
		Action:         c.Query("action"),
		StartTimestamp: startTimestamp,
		EndTimestamp:   endTimestamp,
		ChannelID:      c.Query("channel_id"),
	}

	items := model.TaskGetAllTasks(pageInfo.GetStartIdx(), pageInfo.GetPageSize(), queryParams)
	total := model.TaskCountAllTasks(queryParams)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(tasksToDto(items, true))
	common.ApiSuccess(c, pageInfo)
}

func GetUserTask(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)

	userId := c.GetInt("id")

	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)

	queryParams := model.SyncTaskQueryParams{
		Platform:       constant.TaskPlatform(c.Query("platform")),
		TaskID:         c.Query("task_id"),
		Status:         c.Query("status"),
		Action:         c.Query("action"),
		StartTimestamp: startTimestamp,
		EndTimestamp:   endTimestamp,
	}

	items := model.TaskGetAllUserTask(userId, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), queryParams)
	total := model.TaskCountAllUserTask(userId, queryParams)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(tasksToDto(items, false))
	common.ApiSuccess(c, pageInfo)
}

func tasksToDto(tasks []*model.Task, fillUser bool) []*dto.TaskDto {
	var profiles map[int]model.LogUserProfile
	if fillUser {
		userIds := types.NewSet[int]()
		for _, task := range tasks {
			userIds.Add(task.UserId)
		}
		var err error
		profiles, err = model.GetLogUserProfiles(userIds.Items())
		if err != nil {
			common.SysError("failed to load task log users: " + err.Error())
		}
	}
	result := make([]*dto.TaskDto, len(tasks))
	for i, task := range tasks {
		result[i] = relay.TaskModel2Dto(task)
		if user, ok := profiles[task.UserId]; ok {
			result[i].Username = user.Username
			result[i].DisplayName = user.DisplayName
			result[i].QQId = user.QQId
		}
	}
	return result
}

func UnknownDrawingTasks(c *gin.Context) {
	rows, err := model.UnknownDrawings(c.Request.Context(), c.Query("after"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

func ReconcileDrawingTask(c *gin.Context) {
	var input struct {
		Evidence    string `json:"evidence"`
		Unsubmitted bool   `json:"unsubmitted"`
		Failure     string `json:"failure"`
	}
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.ReconcileDrawing(c.Request.Context(), c.Param("id"), input.Evidence, c.GetInt("id"), input.Unsubmitted, input.Failure); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
