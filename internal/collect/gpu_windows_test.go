package collect

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

func TestLoadNVMLSearchOrder(t *testing.T) {
	const programFiles = `D:\System Program Files`
	const fallback = programFiles + `\NVIDIA Corporation\NVSMI\nvml.dll`
	t.Setenv("ProgramW6432", `C:\Untrusted`)

	for _, test := range []struct {
		name            string
		system32Missing bool
		wantName        string
		wantLoads       int
	}{
		{name: "System32 available", wantName: "nvml.dll", wantLoads: 1},
		{name: "known folder fallback", system32Missing: true, wantName: fallback, wantLoads: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			const system32Flags = windows.LOAD_LIBRARY_SEARCH_SYSTEM32
			const fallbackFlags = system32Flags | windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR
			var loads, folderLookups int
			load := func(path string, file windows.Handle, flags uintptr) (windows.Handle, error) {
				loads++
				switch loads {
				case 1:
					if path != "nvml.dll" || file != 0 || flags != system32Flags || folderLookups != 0 {
						t.Fatalf("first load used path %q, file %d, flags %#x and %d folder lookups", path, file, flags, folderLookups)
					}
					if test.system32Missing {
						return 0, errors.New("DLL missing from System32")
					}
				case 2:
					if path != fallback || file != 0 || flags != fallbackFlags || folderLookups != 1 {
						t.Fatalf("fallback used path %q, file %d, flags %#x and %d folder lookups", path, file, flags, folderLookups)
					}
				default:
					t.Fatalf("unexpected load %d for %q", loads, path)
				}
				return windows.Handle(loads), nil
			}
			knownFolder := func(id *windows.KNOWNFOLDERID, flags uint32) (string, error) {
				folderLookups++
				if *id != *windows.FOLDERID_ProgramFiles || flags != 0 {
					t.Fatalf("folder lookup used ID %v and flags %#x", id, flags)
				}
				return programFiles, nil
			}

			dll, err := loadNVML(load, knownFolder)
			if err != nil || dll == nil || dll.Name != test.wantName || dll.Handle != windows.Handle(test.wantLoads) || loads != test.wantLoads || folderLookups != test.wantLoads-1 {
				t.Fatalf("loading returned DLL %+v and error %v after %d loads and %d folder lookups", dll, err, loads, folderLookups)
			}
		})
	}
}
