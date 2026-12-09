package regress

import (
	"errors"
	"time"
)

func (s *Service) stopLocked(id string) {
	if c, ok := s.stops[id]; ok {
		close(c)
		delete(s.stops, id)
	}
}

// Monitor controls scheduled comparison. action: start, pause or stop.
// Monitoring is off by default and only works for approved demo endpoints.
func (s *Service) SetMonitor(owner, id, action string, intervalSec int, selfHost string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.get(owner, id)
	if err != nil {
		return nil, err
	}
	switch action {
	case "start":
		if ok, why := Approved(x.Request, selfHost); !ok {
			return nil, errors.New("monitoring is only available for approved demo endpoints. " + why)
		}
		if x.BaselineID == "" {
			return nil, errors.New("capture a baseline before starting monitoring")
		}
		if intervalSec < MinInterval || intervalSec > MaxInterval {
			return nil, errors.New("interval must be between 5 and 3600 seconds")
		}
		if _, running := s.stops[id]; !running {
			if len(s.stops) >= MaxMonitorsGlobal {
				return nil, errors.New("too many monitors are running; stop one first")
			}
		}
		s.stopLocked(id)
		stop := make(chan struct{})
		s.stops[id] = stop
		x.Monitor.Status, x.Monitor.IntervalSec, x.Monitor.Runs, x.Monitor.LastError = "running", intervalSec, 0, ""
		go s.loop(owner, id, selfHost, time.Duration(intervalSec)*time.Second, stop)
	case "pause":
		s.stopLocked(id)
		if x.Monitor.Status == "running" {
			x.Monitor.Status = "paused"
		}
	case "stop":
		s.stopLocked(id)
		x.Monitor = Monitor{Status: "stopped", IntervalSec: x.Monitor.IntervalSec}
	default:
		return nil, errors.New("action must be start, pause or stop")
	}
	return x.summary(), nil
}

func (s *Service) loop(owner, id, host string, every time.Duration, stop chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		_, _, err := s.fetchLatest(owner, id, host, "monitor")
		s.mu.Lock()
		x, e := s.get(owner, id)
		if e != nil {
			s.mu.Unlock()
			return
		}
		x.Monitor.LastCheck = now()
		x.Monitor.Runs++
		if err != nil {
			x.Monitor.LastError = err.Error()
		} else {
			x.Monitor.LastSuccess, x.Monitor.LastError = x.Monitor.LastCheck, ""
		}
		if x.Monitor.Runs >= MaxMonitorChecks {
			if s.stops[id] == stop {
				delete(s.stops, id)
				close(stop)
			}
			x.Monitor.Status = "stopped"
			x.Monitor.LastError = "stopped automatically after the maximum number of checks"
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}
