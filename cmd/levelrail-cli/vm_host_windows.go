package main

import "os"

func syncFile(f *os.File) error { return f.Sync() }

func diskBytes(string) int64 { return 0 }

// ref: 5326f4929f1f
