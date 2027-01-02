package dispatcher

// routines is the list of the recurring work beside the loop, in the order in
// which ProcessAll runs it. State in memory belongs to one of them, or is under
// a mutex.
func (r *Reactor) routines() []routine {
	return []routine{
		// A read of large milestones takes minutes.
		{name: "milestones", every: MilestoneEvery, run: r.startMilestones},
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
		{name: "worker-update", every: r.sweep, onEvent: true, run: r.updateWorkers},
	}
}
