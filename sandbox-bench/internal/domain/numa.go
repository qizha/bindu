package domain

type NUMAVerification string

const (
	NUMAVerificationUnconfigured         NUMAVerification = "unconfigured"
	NUMAVerificationConfiguredUnverified NUMAVerification = "configured_unverified"
	NUMAVerificationProcessMaskVerified  NUMAVerification = "process_mask_verified"
	NUMAVerificationGuestMemoryVerified  NUMAVerification = "guest_memory_verified"
)
