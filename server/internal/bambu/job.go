package bambu

import (
	"slices"
	"strconv"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Job 标识打印机正在执行的任务。
type Job struct {
	// IDs 中有一个与拓竹云的任务 ID 相同。新固件两个编号一样，旧固件不同。
	IDs []types.ID `json:"ids,omitzero"`
	// Local 表示打印机明确报告没有云端任务，例如从 SD 卡或局域网发起的打印。
	Local bool `json:"local,omitzero"`
}

// Job 返回打印机上报的任务编号。固件没有上报时为零值。
func (s *Status) Job() (job Job) {
	if s == nil {
		return job
	}
	for _, field := range []Opt[string]{s.TaskID, s.SubtaskID} {
		id, err := strconv.ParseInt(field.V, 10, 64)
		switch {
		case !field.OK || err != nil:
		case id > 0 && !slices.Contains(job.IDs, types.ID(id)):
			job.IDs = append(job.IDs, types.ID(id))
		case id == 0:
			job.Local = true
		}
	}
	job.Local = job.Local && len(job.IDs) == 0
	return job
}

// Same 判断是同一个任务。任一方没有编号时无法判断，返回 false。
func (j Job) Same(other Job) bool {
	return slices.ContainsFunc(j.IDs, func(id types.ID) bool { return slices.Contains(other.IDs, id) })
}

// differs 判断是不同的任务。任一方没有编号时无法判断，返回 false。
func (j Job) differs(other Job) bool {
	return len(j.IDs) > 0 && len(other.IDs) > 0 && !j.Same(other)
}
