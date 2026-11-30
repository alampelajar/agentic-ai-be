package handlers

import ()

type publishFailure struct {
	Status  int
	Code    string
	Message string
}

func (f *publishFailure) Error() string { return f.Message }
