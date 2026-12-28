package store

// ChangeKind names a family of rows whose writes the dashboard lists follow live.
type ChangeKind uint8

// Change kinds a write path reports after touching the rows of that family.
const (
	ChangeDeploys ChangeKind = iota + 1
	ChangeBuilds
	ChangePipelines
	ChangeBackups
	ChangeCertificates
	ChangeIncidents
	ChangeScheduledTasks
	ChangeDomains
)

// ChangeNotifier is told after a write to one family. It must not block or fail the caller.
type ChangeNotifier func(ChangeKind)

// SetChangeNotifier installs fn; nil removes it.
func (db *DB) SetChangeNotifier(fn ChangeNotifier) {
	// ref: f9096a728eb0
	if fn == nil {
		db.changeObs.Store(nil)
		return
	}
	db.changeObs.Store(&fn)
}

func (db *DB) noteChange(k ChangeKind) {
	if p := db.changeObs.Load(); p != nil {
		(*p)(k)
	}
}
