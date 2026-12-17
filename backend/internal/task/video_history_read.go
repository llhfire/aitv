package task

import "infinite-canvas/backend/internal/model"

type VideoHistoryTask struct {
	Task Summary         `json:"task"`
	Logs []model.TaskLog `json:"logs"`
}

type VideoHistoryReader interface {
	TasksWithOptions(string, ListOptions) ([]Summary, error)
	TaskLogs(string, string) ([]model.TaskLog, error)
}

func ReadVideoNodeHistory(reader VideoHistoryReader, userID, canvasID, nodeID string, page, pageSize int) ([]VideoHistoryTask, error) {
	tasks, err := reader.TasksWithOptions(userID, ListOptions{ProjectID: canvasID, VideoNodeID: nodeID, Page: page, Limit: pageSize})
	if err != nil {
		return nil, err
	}
	result := make([]VideoHistoryTask, 0, len(tasks))
	for _, item := range tasks {
		logs, err := reader.TaskLogs(userID, item.ID)
		if err != nil {
			return nil, err
		}
		result = append(result, VideoHistoryTask{Task: item, Logs: logs})
	}
	return result, nil
}
