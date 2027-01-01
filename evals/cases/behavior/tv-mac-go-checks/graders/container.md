---
type: regex
target: { source: file, path: steps.txt }
pattern: '^\$ docker run [\s\S]*golang:[\s\S]*go test \./\.\.\.'
flags: m
---
