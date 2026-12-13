package downloadclients

import "time"

const (
	speedSampleInterval = 2 * time.Second
	speedHistorySize    = 60
)

func (q *Queue) sampleSpeed() {
	q.mu.Lock()
	defer q.mu.Unlock()

	var total int64
	for _, client := range q.clients {
		if client.state.Status == Connected {
			for _, item := range client.items {
				total += item.DownloadSpeed
			}
		}
	}
	if len(q.speedHistory) == speedHistorySize {
		copy(q.speedHistory, q.speedHistory[1:])
		q.speedHistory[speedHistorySize-1] = total
	} else {
		q.speedHistory = append(q.speedHistory, total)
	}
	q.publish(SpeedSampled{BytesPerSecond: total})
}
