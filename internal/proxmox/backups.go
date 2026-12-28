package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Backup states of one guest.
const (
	BackupOK      = "ok"
	BackupStale   = "stale"
	BackupFailed  = "failed"
	BackupMissing = "missing"
)

const taskOK = "OK"

// Task is one vzdump task. ID is the VMID, empty for a job that covers several guests.
type Task struct {
	UPID    string `json:"upid"`
	Node    string `json:"node"`
	ID      string `json:"id"`
	Status  string `json:"status,omitempty"`
	Started int64  `json:"starttime"`
	Ended   int64  `json:"endtime,omitempty"`
}

// GuestBackup is the newest backup of one guest and how it stands.
type GuestBackup struct {
	VMID      int        `json:"vmid"`
	Name      string     `json:"name"`
	Node      string     `json:"node"`
	Type      string     `json:"type"`
	State     string     `json:"state"`
	LastGood  *time.Time `json:"last_good,omitempty"`
	Storage   string     `json:"storage,omitempty"`
	LastError string     `json:"last_error,omitempty"`
}

// Backups is the backup state of the cluster.
type Backups struct {
	Guests []GuestBackup `json:"guests"`
	// Failed lists recent failed tasks, those of multi guest jobs included.
	Failed []Task `json:"failed_tasks"`
	// Storages can take a new backup.
	Storages []string `json:"storages"`
	// Unread names node or storage reads that failed, so a missing backup there is not proven.
	Unread []string `json:"unread,omitempty"`
}

type storageRow struct {
	Storage string `json:"storage"`
}

type volume struct {
	VMID    int   `json:"vmid"`
	Created int64 `json:"ctime"`
}

// Backups reads backup files and vzdump tasks. A guest is stale once its newest file is older than staleAfter.
func (c *Client) Backups(ctx context.Context, staleAfter time.Duration, taskLimit int, now time.Time) (Backups, error) {
	// ref: e8ca86db432f
	rows, err := c.Resources(ctx)
	if err != nil {
		return Backups{}, err
	}
	out := Backups{Guests: []GuestBackup{}, Failed: []Task{}, Storages: []string{}}
	newest := map[int]volume{}
	where := map[int]string{}
	storages := map[string]bool{}
	var tasks []Task
	for _, n := range rows {
		if n.Type != typeNode {
			continue
		}
		base := "/nodes/" + url.PathEscape(n.Node)
		var ts []Task
		if err := c.get(ctx, base+"/tasks?typefilter=vzdump&limit="+strconv.Itoa(taskLimit), &ts); err != nil {
			out.Unread = append(out.Unread, n.Node+" tasks")
		}
		tasks = append(tasks, ts...)
		var sts []storageRow
		if err := c.get(ctx, base+"/storage?content=backup&enabled=1", &sts); err != nil {
			out.Unread = append(out.Unread, n.Node+" storage")
			continue
		}
		for _, s := range sts {
			storages[s.Storage] = true
			var vols []volume
			if err := c.get(ctx, base+"/storage/"+url.PathEscape(s.Storage)+"/content?content=backup", &vols); err != nil {
				out.Unread = append(out.Unread, n.Node+"/"+s.Storage)
				continue
			}
			for _, v := range vols {
				if v.Created > newest[v.VMID].Created {
					newest[v.VMID], where[v.VMID] = v, s.Storage
				}
			}
		}
	}
	for s := range storages {
		out.Storages = append(out.Storages, s)
	}
	sort.Strings(out.Storages)
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Started > tasks[j].Started })
	lastTask := map[string]Task{}
	for _, t := range tasks {
		// A task with no status is still running.
		if t.Status == "" {
			continue
		}
		if t.Status != taskOK {
			out.Failed = append(out.Failed, t)
		}
		if _, seen := lastTask[t.ID]; !seen && t.ID != "" {
			lastTask[t.ID] = t
		}
	}
	for _, r := range rows {
		if (r.Type != TypeQEMU && r.Type != TypeLXC) || r.Template != 0 {
			continue
		}
		g := GuestBackup{VMID: r.VMID, Name: r.Name, Node: r.Node, Type: r.Type, State: BackupMissing, Storage: where[r.VMID]}
		if v, ok := newest[r.VMID]; ok {
			at := time.Unix(v.Created, 0).UTC()
			g.LastGood, g.State = &at, BackupOK
			if now.Sub(at) > staleAfter {
				g.State = BackupStale
			}
		}
		// A failure newer than the newest file is the current state.
		if t, ok := lastTask[strconv.Itoa(r.VMID)]; ok && t.Status != taskOK && t.Started > newest[r.VMID].Created {
			g.State, g.LastError = BackupFailed, t.Status
		}
		out.Guests = append(out.Guests, g)
	}
	sort.Slice(out.Guests, func(i, j int) bool { return out.Guests[i].VMID < out.Guests[j].VMID })
	return out, nil
}

// StartBackup starts a snapshot mode vzdump of one guest and returns the task id.
func (c *Client) StartBackup(ctx context.Context, vmid int, storage string) (string, error) {
	rows, err := c.Resources(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if (r.Type == TypeQEMU || r.Type == TypeLXC) && r.VMID == vmid {
			var upid string
			form := url.Values{"vmid": {strconv.Itoa(vmid)}, "storage": {storage}, "mode": {"snapshot"}}
			err := c.call(ctx, http.MethodPost, "/nodes/"+url.PathEscape(r.Node)+"/vzdump", form, &upid)
			return upid, err
		}
	}
	return "", fmt.Errorf("%w: no guest %d", ErrInvalidConfig, vmid)
}
