package icomlan

import (
	"context"
	"encoding/json"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
)

type serverSweep struct {
	owner   *bridgeSession
	id      uint32
	cancel  context.CancelFunc
	updates chan swr.Report
	done    chan struct{}
	last    time.Time
}

func (s *Server) handleSweep(ctx context.Context, session *bridgeSession, job *serverSweep, p []byte, serialBusy bool) *serverSweep {
	id := big.Uint32(p[17:21])
	if p[16] != 1 && p[16] != 2 {
		return job
	}
	if session.sweepID == id && session.sweepReport != nil {
		if job != nil && job.owner == session && job.id == id {
			job.last = time.Now()
			if p[16] == 2 {
				job.cancel()
			}
		}
		_ = sendSweepPacket(s.control, 3, id, session.sweepReport)
		return job
	}
	if p[16] != 1 {
		if job == nil {
			s.sendSweepReport(session, id, swr.Report{Status: "Barrido cancelado", Final: true})
		}
		return job
	}
	var request swr.Request
	if job != nil || serialBusy || !session.txStarted.IsZero() || !session.powerOffAt.IsZero() ||
		s.cfg.Sweep == nil || json.Unmarshal(p[sweepHeader:], &request) != nil || request.ValidatedPoints() == nil {
		s.sendSweepReport(session, id, swr.Report{Status: "Barrido no disponible o emisora ocupada", Final: true})
		return job
	}
	runCtx, cancel := context.WithCancel(ctx)
	job = &serverSweep{session, id, cancel, make(chan swr.Report, 16), make(chan struct{}), time.Now()}
	s.sendSweepReport(session, id, swr.Report{Status: "Preparando barrido en el servidor"})
	go func(job *serverSweep) {
		defer close(job.done)
		defer close(job.updates)
		defer job.cancel()
		err := s.cfg.Sweep(runCtx, request, func(report swr.Report) { job.updates <- report })
		if err != nil {
			job.updates <- swr.Report{Status: err.Error(), Final: true}
		}
	}(job)
	return job
}

func (s *Server) sendSweepReport(session *bridgeSession, id uint32, report swr.Report) {
	data, err := json.Marshal(report)
	if err != nil {
		return
	}
	session.sweepID, session.sweepReport = id, data
	_ = sendSweepPacket(s.control, 3, id, data)
}
