// Asks KeptBoxMarks.dll as the Explorer does: try.exe DLL PATH... prints which of the three signs each path gets, and how long it took.
#define UNICODE
#include <windows.h>
#include <shlobj.h>
#include <shellapi.h>
#include <cstdio>
int main() {
	int n;
	LPWSTR *a = CommandLineToArgvW(GetCommandLineW(), &n);
	HMODULE dll = LoadLibraryW(a[1]);
	auto get = (HRESULT(WINAPI *)(REFCLSID, REFIID, void **))(void *)GetProcAddress(dll, "DllGetClassObject");
	if (!get) return puts("not loaded"), 1;
	IShellIconOverlayIdentifier *s[3];
	for (int i = 0; i < 3; i++) {
		CLSID c = {0x8E1F4B50u + i, 0x6C0D, 0x4C1A, {0x9B, 0x57, 0x3A, 0x7D, 0x2C, 0x90, 0xE1, 0xA4}};
		IClassFactory *f;
		if (get(c, IID_IClassFactory, (void **)&f) || f->CreateInstance(NULL, IID_IShellIconOverlayIdentifier, (void **)&s[i])) return puts("no class"), 1;
		f->Release();
		wchar_t file[MAX_PATH];
		int index;
		DWORD flags;
		if (s[i]->GetOverlayInfo(file, MAX_PATH, &index, &flags) || !ExtractIconW(NULL, file, index)) return puts("no icon"), 1;
	}
	for (int k = 2; k < n; k++) {
		ULONGLONG t = GetTickCount64();
		const char *names[] = {"problem", "going", "kept"}, *got = "none";
		for (int i = 0; i < 3; i++)
			if (s[i]->IsMemberOf(a[k], 0) == S_OK) got = names[i];
		printf("%s %s\n", got, GetTickCount64() - t > 400 ? "slow" : "soon");
	}
	return 0;
}
