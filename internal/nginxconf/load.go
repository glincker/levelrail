package nginxconf

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultPrefix is where absolute include paths usually point; it is remapped onto the import root.
const DefaultPrefix = "/etc/nginx"

var errLimit = errors.New("import limit reached")

type loader struct {
	root         *os.Root
	prefix       string
	lim          Limits
	files, bytes int
	stack        map[string]bool
	includes     map[*directive]outcome
}

// open loads path (a main file, or a directory) and returns the spliced directive tree.
func load(target, prefix string, lim Limits) (*loader, []*directive, error) {
	// ref: 11458b9a30f2
	info, err := os.Stat(target)
	if err != nil {
		return nil, nil, err
	}
	dir, mains := target, []string(nil)
	if !info.IsDir() {
		dir, mains = filepath.Dir(target), []string{filepath.Base(target)}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	if prefix == "" {
		prefix = DefaultPrefix
	}
	l := &loader{root: root, prefix: path.Clean(prefix), lim: lim, stack: map[string]bool{}, includes: map[*directive]outcome{}}
	if mains == nil {
		if _, err := root.Lstat("nginx.conf"); err == nil {
			mains = []string{"nginx.conf"}
		} else if mains, err = fs.Glob(root.FS(), "*.conf"); err != nil || len(mains) == 0 {
			_ = root.Close()
			return nil, nil, fmt.Errorf("%s holds no nginx.conf or *.conf file", target)
		}
	}
	var out []*directive
	for _, m := range mains {
		ds, err := l.file(m, 0)
		if err != nil {
			_ = root.Close()
			return nil, nil, fmt.Errorf("%s: %w", clean(m), err)
		}
		out = append(out, ds...)
	}
	return l, out, nil
}

// checkPath refuses symlinks anywhere on the way and anything that is not a regular file.
func (l *loader) checkPath(name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := l.root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return errors.New("cannot be read")
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return errors.New("is a symlink, which is not followed")
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return errors.New("is not a regular file")
		}
	}
	return nil
}

func (l *loader) file(name string, depth int) ([]*directive, error) {
	if err := l.checkPath(name); err != nil {
		return nil, err
	}
	if l.files++; l.files > l.lim.MaxFiles {
		return nil, fmt.Errorf("%w: more than %d files", errLimit, l.lim.MaxFiles)
	}
	f, err := l.root.Open(name)
	if err != nil {
		return nil, errors.New("cannot be read")
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, int64(l.lim.MaxBytes-l.bytes)+1))
	if err != nil {
		return nil, errors.New("cannot be read")
	}
	if l.bytes += len(data); l.bytes > l.lim.MaxBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", errLimit, l.lim.MaxBytes)
	}
	ds, err := parse(name, string(data), l.lim.MaxBlockDepth)
	if err != nil {
		return nil, err
	}
	l.stack[name] = true
	defer delete(l.stack, name)
	return l.splice(ds, depth)
}

// splice replaces each include with itself followed by the included directives.
func (l *loader) splice(ds []*directive, depth int) ([]*directive, error) {
	var out []*directive
	for _, d := range ds {
		if d.isBlk {
			sub, err := l.splice(d.block, depth)
			if err != nil {
				return nil, err
			}
			d.block = sub
		}
		out = append(out, d)
		if d.name != "include" || d.isBlk {
			continue
		}
		sub, res, err := l.include(d, depth+1)
		if err != nil {
			return nil, err
		}
		l.includes[d] = res
		out = append(out, sub...)
	}
	return out, nil
}

// include returns an error only for limits; every other problem becomes the include's report row.
func (l *loader) include(d *directive, depth int) ([]*directive, outcome, error) {
	no := func(note string) ([]*directive, outcome, error) {
		return nil, outcome{status: StatusUnsupported, note: note}, nil
	}
	if len(d.args) != 1 {
		return no("include takes one path")
	}
	pat := path.Clean(filepath.ToSlash(d.args[0]))
	if path.IsAbs(pat) {
		rest, ok := strings.CutPrefix(pat, l.prefix+"/")
		if !ok {
			return no("absolute path outside the import root is not read")
		}
		pat = rest
	}
	if !fs.ValidPath(pat) {
		return no("path leaves the import root and is not read")
	}
	if depth > l.lim.MaxIncludeDepth {
		return nil, outcome{}, fmt.Errorf("%w: includes nested deeper than %d", errLimit, l.lim.MaxIncludeDepth)
	}
	names := []string{pat}
	isGlob := strings.ContainsAny(pat, "*?[")
	if isGlob {
		m, err := fs.Glob(l.root.FS(), pat)
		if err != nil {
			return no("pattern is not valid")
		}
		if len(m) == 0 {
			return nil, outcome{status: StatusPartial, note: "pattern matches no file in the import root"}, nil
		}
		sort.Strings(m)
		names = m
	}
	var out []*directive
	var problems []string
	for _, n := range names {
		if l.stack[n] {
			problems = append(problems, clean(n)+" includes itself (loop)")
			continue
		}
		sub, err := l.file(n, depth)
		if errors.Is(err, errLimit) {
			return nil, outcome{}, err
		}
		if err != nil {
			problems = append(problems, clean(n)+" "+err.Error())
			continue
		}
		out = append(out, sub...)
	}
	if len(problems) > 0 {
		return out, outcome{status: StatusUnsupported, note: strings.Join(problems, "; ")}, nil
	}
	return out, outcome{status: StatusMapped, target: "included", note: fmt.Sprintf("%d file(s) read", len(names))}, nil
}
