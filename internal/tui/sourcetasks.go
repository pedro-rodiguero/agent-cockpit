package tui

import (
	"context"
	"time"

	"github.com/pedro-rodiguero/agent-cockpit/internal/source"
)

// sourceActTimeout bounds one call to a source's action: the backend is usually across the network.
const sourceActTimeout = 30 * time.Second

// sourceTask is an external task cockpit completed, kept so u can reopen it.
type sourceTask struct {
	source, sessionID, name string
}

// completeSourceTask closes a task that lives in an external source. The source is asked first
// (done --check): it refuses with the reason when its own rules say the task cannot be closed yet, or
// returns the question to confirm. Only a yes runs done, so nothing changes in the source's backend
// without the person saying so.
func (a *App) completeSourceTask(t tile) {
	ext := a.external(t.sess.Agent)
	if ext == nil {
		a.say(t.sess.Agent + " is no longer installed")
		return
	}
	sid, name, can := t.sess.ID, t.name(), t.sess.Can("reopen")
	id := ext.ItemID(sid)
	a.say("asking " + ext.Name() + " about " + name + "…")
	a.goSafe(func() {
		question, err := a.act(ext, "done", "--check", id)
		a.call(func() {
			if err != nil {
				a.say(err.Error())
				return
			}
			a.confirm(firstOf(question, "complete "+name+"?")+" · y·⏎ yes · n·esc no", func() {
				a.say("completing " + name + "…")
				a.goSafe(func() {
					out, err := a.act(ext, "done", id)
					a.call(func() {
						if err != nil {
							a.say(err.Error())
							return
						}
						a.lastDone, a.lastDoneAt = "", nil
						if can {
							a.lastDoneAt = &sourceTask{source: ext.Name(), sessionID: sid, name: name}
							out = firstOf(out, "done: "+name) + " · u undoes"
						}
						a.dropSession(sid)
						a.refreshSource(ext)
						a.say(firstOf(out, "done: "+name))
					})
				})
			})
		})
	})
}

// reopenSourceTask undoes the last completion of an external task.
func (a *App) reopenSourceTask() {
	last := a.lastDoneAt
	a.lastDoneAt = nil
	ext := a.external(last.source)
	if ext == nil {
		a.say(last.source + " is no longer installed")
		return
	}
	a.say("reopening " + last.name + "…")
	a.goSafe(func() {
		out, err := a.act(ext, "reopen", ext.ItemID(last.sessionID))
		a.call(func() {
			if err != nil {
				a.say(err.Error())
				return
			}
			a.refreshSource(ext)
			a.say(firstOf(out, "reopened "+last.name))
		})
	})
}

func (a *App) external(name string) *source.External {
	if a.col == nil {
		return nil
	}
	return a.col.External(name)
}

func (a *App) act(ext *source.External, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sourceActTimeout)
	defer cancel()
	return ext.Act(ctx, args...)
}

// refreshSource makes the next pass ask the source again and starts that pass now.
func (a *App) refreshSource(ext *source.External) {
	ext.Expire()
	select {
	case a.collectNow <- struct{}{}:
	default:
	}
}

// call runs fn on the event loop.
func (a *App) call(fn func()) { a.post(event{kind: evCall, fn: fn}) }
