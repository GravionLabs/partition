// The messages to the owner (docs/watching.md#notifications). The notifier only
// reads what the reaction loop and the workers left in the store, and runs on
// its own, so a slow or dead receiver holds up nothing.

package dispatcher

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/notify"
	"github.com/GravionLabs/partition/internal/store"
)

const (
	// DefaultNotifyEvery is how often the notifier looks for cases.
	DefaultNotifyEvery = 10 * time.Second
	// workerGone is how long a worker is not seen before the owner is told.
	workerGone = 10 * time.Minute
	// redLasts is how long a base is red before the owner is told.
	redLasts = 10 * time.Minute
	// At most notifyLimit messages of single cases go out in notifyWindow.
	notifyWindow = 10 * time.Minute
	notifyLimit  = 10
	// A message is tried for notifyTries, after a growing wait of at most
	// notifyRetryMax.
	notifyTries    = time.Hour
	notifyRetryMax = 5 * time.Minute
)

// Sender delivers one message; *notify.Client is one.
type Sender interface {
	Send(ctx context.Context, m notify.Message) error
}

// NotifierOptions configure a Notifier.
type NotifierOptions struct {
	// Store holds the log and the cases. Required.
	Store *store.Store
	// Sender takes the messages. Required.
	Sender Sender
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Every is the interval of Run; zero is DefaultNotifyEvery.
	Every time.Duration
	// Logger receives the failures and the dropped cases; nil discards them.
	Logger *slog.Logger
}

// Notifier tells the owner of handovers, silent workers, release conflicts,
// collecting issues, new secret scanning alerts, an idle instance and red bases.
type Notifier struct {
	store  *store.Store
	sender Sender
	now    func() time.Time
	every  time.Duration
	log    *slog.Logger

	// started is when it began to look: a worker is not silent for a time in
	// which no dispatcher was there to see it.
	started time.Time
	// next is when a failed delivery is tried again, wait what led there.
	next time.Time
	wait time.Duration
}

// NewNotifier returns a notifier.
func NewNotifier(opts NotifierOptions) (*Notifier, error) {
	if opts.Store == nil || opts.Sender == nil {
		return nil, errors.New("dispatcher: a notifier needs a store and a sender")
	}
	n := &Notifier{store: opts.Store, sender: opts.Sender, now: opts.Now, every: opts.Every, log: opts.Logger}
	if n.now == nil {
		n.now = time.Now
	}
	if n.every <= 0 {
		n.every = DefaultNotifyEvery
	}
	if n.log == nil {
		n.log = slog.New(slog.DiscardHandler)
	}
	n.started = n.now()
	return n, nil
}

// Run looks and sends every Every until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	ticker := time.NewTicker(n.every)
	defer ticker.Stop()
	for {
		if err := n.Once(ctx); err != nil && ctx.Err() == nil {
			n.log.Warn("notifications failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Once collects the new cases and sends what is due. It is not safe for
// concurrent use.
func (n *Notifier) Once(ctx context.Context) error {
	now := n.now()
	scan := store.NotifyScan{
		Now: now, HandoverSince: now.Add(-notifyTries),
		Handover: notify.ReasonHandover, Silent: notify.ReasonWorkerSilent, Back: notify.ReasonWorkerBack,
		ReleaseConflict: notify.ReasonReleaseConflict, SyncStopped: events.SyncStopped,
		Refinement: notify.ReasonRefinement, RefineShown: EventRefineShown,
		SecretScanning: notify.ReasonSecretScanning, SecretsOpen: events.SecretScanningOpen,
		Idle:     notify.ReasonIdle,
		Reverted: notify.ReasonMergeTakenBack, RevertDone: events.RedRevertDone,
		RevertAsks: notify.ReasonRevertAsks, RevertAsked: events.RedRevertAsked,
		BaseRed: notify.ReasonBaseRed, BaseGreen: notify.ReasonBaseGreen, RedBefore: now.Add(-redLasts),
	}
	if now.Sub(n.started) >= workerGone {
		scan.SilentBefore = now.Add(-workerGone)
	}
	if err := n.store.CollectNotifications(ctx, scan); err != nil {
		return err
	}
	if now.Before(n.next) {
		return nil
	}
	open, err := n.store.OpenNotifications(ctx)
	if err != nil || len(open) == 0 {
		return err
	}
	sent, summarized, err := n.store.SentNotifications(ctx, now.Add(-notifyWindow))
	if err != nil {
		return err
	}
	if sent+len(open) <= notifyLimit {
		for _, c := range open {
			m := notify.Item(c.Reason, c.Item.Repo, c.Item.Number)
			if c.Reason == notify.ReasonRefinement {
				m = notify.Refinement(c.Item.Repo, c.Item.Number, c.Questions)
			}
			if c.Reason == notify.ReasonSecretScanning {
				m = notify.SecretScanning(c.Item.Repo)
			}
			if c.Reason == notify.ReasonBaseRed || c.Reason == notify.ReasonBaseGreen {
				m = notify.Base(c.Reason, c.Item.Repo, c.Branch)
			}
			// A commit pushed without a pull request has no number to link.
			if c.Reason == notify.ReasonRevertAsks && c.Item.Number == 0 {
				m = notify.Commits(c.Reason, c.Item.Repo)
			}
			if done, err := n.deliver(ctx, m, []string{c.Key}, c.Key, false); !done {
				return err
			}
		}
		return nil
	}
	// Too many: one message names their number. After it, further cases
	// collect until the window is over.
	if summarized {
		return nil
	}
	keys := make([]string, len(open))
	for i, c := range open {
		keys[i] = c.Key
	}
	_, err = n.deliver(ctx, notify.Many(len(open)), keys, "many/"+strconv.FormatInt(now.UnixNano(), 10), true)
	return err
}

// deliver sends one message for the cases. After a failure it drops the cases
// that were tried long enough and reports false.
func (n *Notifier) deliver(ctx context.Context, m notify.Message, keys []string, id string, summary bool) (bool, error) {
	failure := n.sender.Send(ctx, m)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	now := n.now()
	if failure == nil {
		n.next, n.wait = time.Time{}, 0
		err := n.store.NotificationsSent(ctx, keys, id, summary, now)
		return err == nil, err
	}
	n.wait = min(max(2*n.wait, n.every), notifyRetryMax)
	n.next = now.Add(n.wait)
	n.log.Warn("message not sent, tried again", "error", failure)
	dropped, err := n.store.DropNotifications(ctx, now.Add(-notifyTries), now)
	for _, c := range dropped {
		n.log.Error("message dropped after an hour", "item", c.Item.String(), "reason", c.Reason)
	}
	return false, err
}
