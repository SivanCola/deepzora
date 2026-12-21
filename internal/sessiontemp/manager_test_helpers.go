package sessiontemp

import filelock "github.com/SivanCola/deepzora/internal/identitylock"

func tryLockForTest(path string) (func(), error) {
	return filelock.Acquire(nilContext(), path)
}
