// KeptBox's signs on files in the Explorer (ADR 0091): three icon overlays, for what is on the server, on its way there, and what cannot go.
// The Explorer loads this file into itself, and so does every program that shows its file window. So it does little: it looks whether the
// path is in a kept folder, which costs nothing, and only then asks the KeptBox program, on a pipe only this person can answer on, and waits
// for a quarter of a second at most. With no program running there is no pipe, and no sign.

#define WIN32_LEAN_AND_MEAN
#define UNICODE
#define _UNICODE
#include <windows.h>
#include <sddl.h>
#include <shlobj.h>
#include <new>
#include <string>

static HMODULE self;
static LONG alive;

// {8E1F4B5n-6C0D-4C1A-9B57-3A7D2C90E1A4}
static CLSID classOf(int n) { return {0x8E1F4B50u + n, 0x6C0D, 0x4C1A, {0x9B, 0x57, 0x3A, 0x7D, 0x2C, 0x90, 0xE1, 0xA4}}; }
static const char *const marks[3] = {"problem", "going", "kept"}; // the order the Explorer asks in, and of the icons in this file

static std::wstring lower(std::wstring s) {
	if (!s.empty()) CharLowerBuffW(&s[0], (DWORD)s.size());
	return s;
}

// kept says whether path is a kept folder or in one. The program writes them down for this; read again after two seconds.
static bool kept(const std::wstring &path) {
	static SRWLOCK lock = SRWLOCK_INIT;
	static std::wstring folders; // each in small letters with a \ and a zero after
	static ULONGLONG until;
	AcquireSRWLockExclusive(&lock);
	ULONGLONG now = GetTickCount64();
	if (now >= until) {
		until = now + 2000;
		folders.clear();
		wchar_t some[8192];
		DWORD size = sizeof some;
		if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\KeptBox", L"Folders", RRF_RT_REG_MULTI_SZ, NULL, some, &size) == ERROR_SUCCESS)
			for (const wchar_t *f = some; *f; f += wcslen(f) + 1) {
				folders += lower(f);
				if (folders.back() != L'\\') folders += L'\\';
				folders += L'\0';
			}
	}
	std::wstring p = lower(path) + L'\\';
	bool in = false;
	for (size_t i = 0; i < folders.size() && !in;) {
		size_t n = wcslen(folders.c_str() + i);
		in = p.compare(0, n, folders, i, n) == 0;
		i += n + 1;
	}
	ReleaseSRWLockExclusive(&lock);
	return in;
}

static std::wstring pipeName() {
	std::wstring name;
	HANDLE token;
	if (!OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token)) return name;
	alignas(TOKEN_USER) BYTE user[256];
	DWORD n;
	LPWSTR sid;
	if (GetTokenInformation(token, TokenUser, user, sizeof user, &n) && ConvertSidToStringSidW(((TOKEN_USER *)user)->User.Sid, &sid)) {
		name = std::wstring(L"\\\\.\\pipe\\KeptBox-") + sid;
		LocalFree(sid);
	}
	CloseHandle(token);
	return name;
}

static bool done(HANDLE pipe, BOOL now, OVERLAPPED *o, DWORD *n, ULONGLONG end) {
	if (!now && GetLastError() != ERROR_IO_PENDING) return false;
	ULONGLONG t = GetTickCount64();
	if (WaitForSingleObject(o->hEvent, t < end ? (DWORD)(end - t) : 0) != WAIT_OBJECT_0) {
		CancelIo(pipe);
		GetOverlappedResult(pipe, o, n, TRUE); // it is over before o goes
		return false;
	}
	return GetOverlappedResult(pipe, o, n, FALSE);
}

static std::string ask(const std::wstring &path) {
	static const std::wstring name = pipeName();
	std::string said;
	char line[4096 * 3];
	int size = WideCharToMultiByte(CP_UTF8, 0, path.c_str(), (int)path.size(), line, sizeof line, NULL, NULL);
	if (name.empty() || size <= 0) return said;
	ULONGLONG end = GetTickCount64() + 250;
	HANDLE pipe;
	while ((pipe = CreateFileW(name.c_str(), GENERIC_READ | GENERIC_WRITE, 0, NULL, OPEN_EXISTING, FILE_FLAG_OVERLAPPED | SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION, NULL)) == INVALID_HANDLE_VALUE)
		if (GetLastError() != ERROR_PIPE_BUSY || GetTickCount64() >= end || !WaitNamedPipeW(name.c_str(), 50)) return said;
	OVERLAPPED o = {};
	o.hEvent = CreateEventW(NULL, TRUE, FALSE, NULL);
	DWORD n = 0;
	char back[32];
	if (o.hEvent && done(pipe, WriteFile(pipe, line, size, NULL, &o), &o, &n, end) && n == (DWORD)size) {
		ResetEvent(o.hEvent);
		if (done(pipe, ReadFile(pipe, back, sizeof back, NULL, &o), &o, &n, end)) said.assign(back, n);
	}
	if (o.hEvent) CloseHandle(o.hEvent);
	CloseHandle(pipe);
	return said;
}

// markOf keeps the last answer for a moment: the Explorer asks for each of the three signs in turn.
static std::string markOf(const std::wstring &path) {
	static SRWLOCK lock = SRWLOCK_INIT;
	static std::wstring last;
	static std::string was;
	static ULONGLONG at;
	AcquireSRWLockExclusive(&lock);
	bool same = path == last && GetTickCount64() - at < 300;
	std::string m = was;
	ReleaseSRWLockExclusive(&lock);
	if (same) return m;
	m = ask(path);
	if (m == "paused") m = "going";
	if (m == "conflict") m = "problem";
	AcquireSRWLockExclusive(&lock);
	last = path, was = m, at = GetTickCount64();
	ReleaseSRWLockExclusive(&lock);
	return m;
}

class Sign : public IShellIconOverlayIdentifier {
	LONG refs = 1;
	int n;

public:
	Sign(int n) : n(n) { InterlockedIncrement(&alive); }
	virtual ~Sign() { InterlockedDecrement(&alive); }
	STDMETHODIMP QueryInterface(REFIID id, void **out) override {
		if (!out) return E_POINTER;
		*out = IsEqualIID(id, IID_IUnknown) || IsEqualIID(id, IID_IShellIconOverlayIdentifier) ? this : NULL;
		if (!*out) return E_NOINTERFACE;
		AddRef();
		return S_OK;
	}
	STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&refs); }
	STDMETHODIMP_(ULONG) Release() override {
		LONG left = InterlockedDecrement(&refs);
		if (!left) delete this;
		return left;
	}
	STDMETHODIMP IsMemberOf(LPCWSTR path, DWORD) override {
		if (!path) return S_FALSE;
		try {
			return kept(path) && markOf(path) == marks[n] ? S_OK : S_FALSE;
		} catch (...) { // nothing of this ends the Explorer
			return S_FALSE;
		}
	}
	STDMETHODIMP GetOverlayInfo(LPWSTR file, int size, int *index, DWORD *flags) override {
		if (!file || !index || !flags) return E_POINTER;
		DWORD len = GetModuleFileNameW(self, file, size);
		if (!len || len >= (DWORD)size) return E_FAIL;
		*index = n;
		*flags = ISIOI_ICONFILE | ISIOI_ICONINDEX;
		return S_OK;
	}
	STDMETHODIMP GetPriority(int *priority) override {
		if (!priority) return E_POINTER;
		*priority = n;
		return S_OK;
	}
};

class Maker : public IClassFactory {
	LONG refs = 1;
	int n;

public:
	Maker(int n) : n(n) { InterlockedIncrement(&alive); }
	virtual ~Maker() { InterlockedDecrement(&alive); }
	STDMETHODIMP QueryInterface(REFIID id, void **out) override {
		if (!out) return E_POINTER;
		*out = IsEqualIID(id, IID_IUnknown) || IsEqualIID(id, IID_IClassFactory) ? this : NULL;
		if (!*out) return E_NOINTERFACE;
		AddRef();
		return S_OK;
	}
	STDMETHODIMP_(ULONG) AddRef() override { return InterlockedIncrement(&refs); }
	STDMETHODIMP_(ULONG) Release() override {
		LONG left = InterlockedDecrement(&refs);
		if (!left) delete this;
		return left;
	}
	STDMETHODIMP CreateInstance(IUnknown *outer, REFIID id, void **out) override {
		if (!out) return E_POINTER;
		*out = NULL;
		if (outer) return CLASS_E_NOAGGREGATION;
		Sign *s = new (std::nothrow) Sign(n);
		if (!s) return E_OUTOFMEMORY;
		HRESULT r = s->QueryInterface(id, out);
		s->Release();
		return r;
	}
	STDMETHODIMP LockServer(BOOL on) override {
		on ? InterlockedIncrement(&alive) : InterlockedDecrement(&alive);
		return S_OK;
	}
};

STDAPI DllGetClassObject(REFCLSID c, REFIID id, void **out) {
	if (!out) return E_POINTER;
	*out = NULL;
	for (int n = 0; n < 3; n++) {
		if (!IsEqualCLSID(c, classOf(n))) continue;
		Maker *m = new (std::nothrow) Maker(n);
		if (!m) return E_OUTOFMEMORY;
		HRESULT r = m->QueryInterface(id, out);
		m->Release();
		return r;
	}
	return CLASS_E_CLASSNOTAVAILABLE;
}

STDAPI DllCanUnloadNow() { return alive ? S_FALSE : S_OK; }

BOOL WINAPI DllMain(HINSTANCE dll, DWORD why, LPVOID) {
	if (why == DLL_PROCESS_ATTACH) {
		self = dll;
		DisableThreadLibraryCalls(dll);
	}
	return TRUE;
}
