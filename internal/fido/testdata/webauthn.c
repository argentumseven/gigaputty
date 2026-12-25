// A stand-in for webauthn.dll. It writes down what it was asked for, as the
// header of Microsoft declares it, and answers what the test wants. Only for
// tests.
#include <windows.h>
#include <stdio.h>
#include <webauthn.h>

#define API __declspec(dllexport)

static char seen[8192];
static BYTE auth[2048], sig[256];
static DWORD nauth, nsig;
static HRESULT hr;
static int blocks, freed;
static GUID one = {1, 2, 3, {4, 5, 6, 7, 8, 9, 10, 11}};
static HANDLE stop;

static void put(const char *name, const void *p, size_t n) {
	char *s = seen + strlen(seen);
	s += sprintf(s, "%s=", name);
	for (size_t i = 0; i < n; i++)
		s += sprintf(s, "%02x", ((const BYTE *)p)[i]);
	strcat(s, "\n");
}
static void num(const char *name, long long n) { sprintf(seen + strlen(seen), "%s=%lld\n", name, n); }
static void str(const char *name, const wchar_t *w) { sprintf(seen + strlen(seen), "%s=%ls\n", name, w ? w : L"(null)"); }

API const char *StubSeen(void) { return seen; }
API int StubFreed(void) { return freed; }
API void StubAnswer(int h, int b, const BYTE *a, DWORD na, const BYTE *s, DWORD ns) {
	seen[0] = 0;
	hr = h;
	blocks = b;
	memcpy(auth, a, na);
	memcpy(sig, s, ns);
	nauth = na;
	nsig = ns;
	if (stop == NULL)
		stop = CreateEventW(NULL, TRUE, FALSE, NULL);
	ResetEvent(stop);
}

static HRESULT done(void) {
	if (blocks)
		return WaitForSingleObject(stop, 10000) == WAIT_OBJECT_0 ? (HRESULT)0x80090036 : E_FAIL;
	return hr;
}

API DWORD WINAPI WebAuthNGetApiVersionNumber(void) { return 1; }
API HRESULT WINAPI WebAuthNGetCancellationId(GUID *id) {
	*id = one;
	return S_OK;
}
API HRESULT WINAPI WebAuthNCancelCurrentOperation(const GUID *id) {
	if (memcmp(id, &one, sizeof(one)) == 0)
		SetEvent(stop);
	return S_OK;
}

static void extensions(const WEBAUTHN_EXTENSIONS *e) {
	num("extensions", e->cExtensions);
	for (DWORD i = 0; i < e->cExtensions; i++) {
		str("extension", e->pExtensions[i].pwszExtensionIdentifier);
		put("value", e->pExtensions[i].pvExtension, e->pExtensions[i].cbExtension);
	}
}

API HRESULT WINAPI WebAuthNAuthenticatorGetAssertion(HWND w, LPCWSTR rp, PCWEBAUTHN_CLIENT_DATA c, PCWEBAUTHN_AUTHENTICATOR_GET_ASSERTION_OPTIONS o, PWEBAUTHN_ASSERTION *out) {
	num("window", IsWindow(w));
	str("rp", rp);
	num("clientVersion", c->dwVersion);
	put("message", c->pbClientDataJSON, c->cbClientDataJSON);
	str("hash", c->pwszHashAlgId);
	num("version", o->dwVersion);
	num("timeout", o->dwTimeoutMilliseconds);
	num("credentials", o->CredentialList.cCredentials);
	num("credentialVersion", o->CredentialList.pCredentials[0].dwVersion);
	put("handle", o->CredentialList.pCredentials[0].pbId, o->CredentialList.pCredentials[0].cbId);
	str("kind", o->CredentialList.pCredentials[0].pwszCredentialType);
	extensions(&o->Extensions);
	num("attachment", o->dwAuthenticatorAttachment);
	num("required", o->dwUserVerificationRequirement == WEBAUTHN_USER_VERIFICATION_REQUIREMENT_REQUIRED);
	num("discouraged", o->dwUserVerificationRequirement == WEBAUTHN_USER_VERIFICATION_REQUIREMENT_DISCOURAGED);
	num("flags", o->dwFlags);
	num("appid", o->pwszU2fAppId != NULL || o->pbU2fAppId != NULL);
	num("cancel", memcmp(o->pCancellationId, &one, sizeof(one)) == 0);
	num("more", o->pAllowCredentialList != NULL);
	*out = NULL;
	HRESULT r = done();
	if (SUCCEEDED(r)) {
		WEBAUTHN_ASSERTION *a = calloc(1, sizeof(*a));
		a->dwVersion = 1;
		a->cbAuthenticatorData = nauth;
		a->pbAuthenticatorData = auth;
		a->cbSignature = nsig;
		a->pbSignature = sig;
		a->Credential = o->CredentialList.pCredentials[0];
		*out = a;
	}
	return r;
}

API HRESULT WINAPI WebAuthNAuthenticatorMakeCredential(HWND w, PCWEBAUTHN_RP_ENTITY_INFORMATION rp, PCWEBAUTHN_USER_ENTITY_INFORMATION u, PCWEBAUTHN_COSE_CREDENTIAL_PARAMETERS p, PCWEBAUTHN_CLIENT_DATA c, PCWEBAUTHN_AUTHENTICATOR_MAKE_CREDENTIAL_OPTIONS o, PWEBAUTHN_CREDENTIAL_ATTESTATION *out) {
	num("window", IsWindow(w));
	num("rpVersion", rp->dwVersion);
	str("rp", rp->pwszId);
	str("rpName", rp->pwszName);
	str("rpIcon", rp->pwszIcon);
	num("userVersion", u->dwVersion);
	put("user", u->pbId, u->cbId);
	str("userName", u->pwszName);
	str("userIcon", u->pwszIcon);
	str("userDisplay", u->pwszDisplayName);
	num("parameters", p->cCredentialParameters);
	num("parameterVersion", p->pCredentialParameters[0].dwVersion);
	str("kind", p->pCredentialParameters[0].pwszCredentialType);
	num("algorithm", p->pCredentialParameters[0].lAlg);
	num("challenge", c->cbClientDataJSON);
	str("hash", c->pwszHashAlgId);
	num("version", o->dwVersion);
	num("timeout", o->dwTimeoutMilliseconds);
	num("exclude", o->CredentialList.cCredentials);
	extensions(&o->Extensions);
	num("crossPlatform", o->dwAuthenticatorAttachment == WEBAUTHN_AUTHENTICATOR_ATTACHMENT_CROSS_PLATFORM);
	num("resident", o->bRequireResidentKey);
	num("required", o->dwUserVerificationRequirement == WEBAUTHN_USER_VERIFICATION_REQUIREMENT_REQUIRED);
	num("discouraged", o->dwUserVerificationRequirement == WEBAUTHN_USER_VERIFICATION_REQUIREMENT_DISCOURAGED);
	num("none", o->dwAttestationConveyancePreference == WEBAUTHN_ATTESTATION_CONVEYANCE_PREFERENCE_NONE);
	num("flags", o->dwFlags);
	num("cancel", memcmp(o->pCancellationId, &one, sizeof(one)) == 0);
	num("more", o->pExcludeCredentialList != NULL);
	*out = NULL;
	HRESULT r = done();
	if (SUCCEEDED(r)) {
		WEBAUTHN_CREDENTIAL_ATTESTATION *a = calloc(1, sizeof(*a));
		a->dwVersion = 3;
		a->pwszFormatType = L"none";
		a->cbAuthenticatorData = nauth;
		a->pbAuthenticatorData = auth;
		*out = a;
	}
	return r;
}

API void WINAPI WebAuthNFreeAssertion(PWEBAUTHN_ASSERTION a) {
	free(a);
	freed++;
}
API void WINAPI WebAuthNFreeCredentialAttestation(PWEBAUTHN_CREDENTIAL_ATTESTATION a) {
	free(a);
	freed++;
}
