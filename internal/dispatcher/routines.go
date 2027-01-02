package dispatcher

// routines is the list of the recurring work beside the loop, in the order in
// which ProcessAll runs it. State in memory belongs to one of them, or is under
// a mutex.
func (r *Reactor) routines() []routine {
	return []routine{
		r.milestonesRoutine(),
		r.flakyRoutine(),
		r.alertsRoutine(),
		r.redBaseRoutine(),
		r.releaseSyncRoutine(),
		r.onboardRoutine(),
		r.replayRoutine(),
		r.plansRoutine(),
		r.breakdownsRoutine(),
		r.acceptRoutine(),
		r.refineRoutine(),
		r.waitsRoutine(),
		r.baseMovesRoutine(),
		r.patternsRoutine(),
		r.rhythmsRoutine(),
		r.proposalsRoutine(),
		{name: "worker-update", every: r.sweep, onEvent: true, run: r.updateWorkers},
	}
}
