package main

import (
	"github.com/antiartificial/contextdb/pkg/client"
	"time"
)

type snapshotArtifactManifestOptions struct {
	Namespace    string
	BackupPath   string
	BackupMarker string
	CreatedAt    time.Time
}

type snapshotArtifactManifest struct {
	SchemaVersion    int                    `json:"schema_version"`
	Namespace        string                 `json:"namespace"`
	BackupFile       string                 `json:"backup_file"`
	BackupBytes      int64                  `json:"backup_bytes"`
	ChecksumSHA256   string                 `json:"checksum_sha256"`
	CreatedAt        string                 `json:"created_at"`
	ContextDBVersion string                 `json:"contextdb_version"`
	BackupMarker     string                 `json:"backup_marker,omitempty"`
	Records          snapshotArtifactCounts `json:"records"`
}

type snapshotArtifactCounts struct {
	Lines   int `json:"lines"`
	Nodes   int `json:"nodes"`
	Edges   int `json:"edges"`
	Sources int `json:"sources"`
}

type snapshotArtifactVerifyReport struct {
	OK               bool                   `json:"ok"`
	Manifest         string                 `json:"manifest"`
	BackupFile       string                 `json:"backup_file"`
	ExpectedBytes    int64                  `json:"expected_bytes"`
	ActualBytes      int64                  `json:"actual_bytes"`
	ExpectedSHA256   string                 `json:"expected_sha256"`
	ActualSHA256     string                 `json:"actual_sha256"`
	ExpectedRecords  snapshotArtifactCounts `json:"expected_records"`
	ActualRecords    snapshotArtifactCounts `json:"actual_records"`
	ContextDBVersion string                 `json:"contextdb_version"`
	ManifestVersion  string                 `json:"manifest_contextdb_version"`
	SchemaVersion    int                    `json:"schema_version"`
	ValidationErrors []string               `json:"validation_errors,omitempty"`
}

type snapshotRehearsalReport struct {
	OK                       bool                         `json:"ok"`
	Namespace                string                       `json:"namespace"`
	RehearsedAt              string                       `json:"rehearsed_at"`
	TargetNamespace          string                       `json:"target_namespace"`
	RecommendedImportCommand string                       `json:"recommended_import_command"`
	Verification             snapshotArtifactVerifyReport `json:"verification"`
	Restore                  client.SnapshotReport        `json:"restore"`
}

type snapshotPromotionReceiptOptions struct {
	Namespace  string
	BackupPath string
	Note       string
	ImportedAt time.Time
	Report     client.SnapshotReport
}

type snapshotPromotionReceipt struct {
	SchemaVersion    int                   `json:"schema_version"`
	Namespace        string                `json:"namespace"`
	BackupFile       string                `json:"backup_file"`
	PromotedAt       string                `json:"promoted_at"`
	ContextDBVersion string                `json:"contextdb_version"`
	PromotionNote    string                `json:"promotion_note,omitempty"`
	ImportReport     client.SnapshotReport `json:"import_report"`
}

type snapshotPromotionReceiptVerifyReport struct {
	OK                 bool                   `json:"ok"`
	PromotionReport    string                 `json:"promotion_report"`
	Manifest           string                 `json:"manifest"`
	ReceiptNamespace   string                 `json:"receipt_namespace"`
	ImportNamespace    string                 `json:"import_namespace"`
	ReceiptBackupFile  string                 `json:"receipt_backup_file"`
	ManifestBackupFile string                 `json:"manifest_backup_file"`
	ReceiptVersion     string                 `json:"receipt_contextdb_version"`
	ManifestVersion    string                 `json:"manifest_contextdb_version"`
	ImportedRecords    snapshotArtifactCounts `json:"imported_records"`
	ManifestRecords    snapshotArtifactCounts `json:"manifest_records"`
	PromotedAt         string                 `json:"promoted_at"`
	ValidationErrors   []string               `json:"validation_errors,omitempty"`
}

type snapshotLifecycleSummary struct {
	Namespace    string `json:"namespace"`
	CreatedAt    string `json:"created_at"`
	Backup       string `json:"backup"`
	Manifest     string `json:"manifest"`
	Rehearsal    string `json:"rehearsal"`
	Promotion    string `json:"promotion"`
	ReceiptCheck string `json:"receipt_check"`
	Promoted     bool   `json:"promoted"`
}

type snapshotLifecycleVerifyReport struct {
	OK               bool     `json:"ok"`
	Summary          string   `json:"summary"`
	Namespace        string   `json:"namespace"`
	CreatedAt        string   `json:"created_at"`
	Promoted         bool     `json:"promoted"`
	Backup           string   `json:"backup"`
	BackupExists     bool     `json:"backup_exists"`
	Manifest         string   `json:"manifest"`
	ManifestExists   bool     `json:"manifest_exists"`
	ManifestOK       bool     `json:"manifest_ok"`
	Rehearsal        string   `json:"rehearsal"`
	RehearsalExists  bool     `json:"rehearsal_exists"`
	RehearsalOK      bool     `json:"rehearsal_ok"`
	Promotion        string   `json:"promotion,omitempty"`
	PromotionExists  bool     `json:"promotion_exists"`
	PromotionOK      bool     `json:"promotion_ok"`
	ReceiptCheck     string   `json:"receipt_check,omitempty"`
	ReceiptCheckOK   bool     `json:"receipt_check_ok"`
	ValidationErrors []string `json:"validation_errors,omitempty"`
}

type snapshotLifecycleRetentionReport struct {
	OK               bool                               `json:"ok"`
	Dir              string                             `json:"dir"`
	Namespace        string                             `json:"namespace,omitempty"`
	Keep             int                                `json:"keep"`
	TotalBundles     int                                `json:"total_bundles"`
	KeepBundles      int                                `json:"keep_bundles"`
	PruneableBundles int                                `json:"pruneable_bundles"`
	DeleteCommands   []string                           `json:"delete_commands,omitempty"`
	Bundles          []snapshotLifecycleRetentionBundle `json:"bundles"`
	ValidationErrors []string                           `json:"validation_errors,omitempty"`
}

type snapshotLifecycleRetentionBundle struct {
	Namespace string                               `json:"namespace"`
	CreatedAt string                               `json:"created_at"`
	Summary   string                               `json:"summary"`
	Promoted  bool                                 `json:"promoted"`
	Decision  string                               `json:"decision"`
	Reason    string                               `json:"reason"`
	Artifacts []snapshotLifecycleRetentionArtifact `json:"artifacts"`
	sortTime  time.Time
}

type snapshotLifecycleRetentionArtifact struct {
	Kind           string `json:"kind"`
	Path           string `json:"path"`
	Exists         bool   `json:"exists"`
	Bytes          int64  `json:"bytes,omitempty"`
	ChecksumSHA256 string `json:"checksum_sha256,omitempty"`
}

type snapshotLifecycleIndexOptions struct {
	Dir       string
	Namespace string
	Keep      int
	CreatedAt time.Time
}

type snapshotLifecycleIndexPublishOptions struct {
	PublishURL string
	Method     string
	Token      string
	DryRun     bool
	ReceiptOut string
}

type snapshotLifecycleIndexPublishDriftOptions struct {
	PublishedURL string
	Method       string
	Token        string
}

type snapshotLifecycleIndexPublishFreshnessOptions struct {
	PublishedURL string
	Method       string
	Token        string
	MaxAge       time.Duration
	Now          time.Time
}

type snapshotLifecycleIndex struct {
	SchemaVersion    int                                `json:"schema_version"`
	IndexFile        string                             `json:"index_file"`
	GeneratedAt      string                             `json:"generated_at"`
	ContextDBVersion string                             `json:"contextdb_version"`
	Dir              string                             `json:"dir"`
	Namespace        string                             `json:"namespace,omitempty"`
	Keep             int                                `json:"keep"`
	TotalBundles     int                                `json:"total_bundles"`
	KeepBundles      int                                `json:"keep_bundles"`
	PruneableBundles int                                `json:"pruneable_bundles"`
	DeleteCommands   []string                           `json:"delete_commands,omitempty"`
	Bundles          []snapshotLifecycleRetentionBundle `json:"bundles"`
}

type snapshotLifecycleIndexVerifyReport struct {
	OK                bool                                  `json:"ok"`
	IndexFile         string                                `json:"index_file"`
	SchemaVersion     int                                   `json:"schema_version"`
	ContextDBVersion  string                                `json:"contextdb_version"`
	TotalBundles      int                                   `json:"total_bundles"`
	TotalArtifacts    int                                   `json:"total_artifacts"`
	VerifiedArtifacts int                                   `json:"verified_artifacts"`
	ValidationErrors  []string                              `json:"validation_errors,omitempty"`
	Artifacts         []snapshotLifecycleIndexArtifactCheck `json:"artifacts"`
}

type snapshotLifecycleIndexArtifactCheck struct {
	Kind           string   `json:"kind"`
	Path           string   `json:"path"`
	Exists         bool     `json:"exists"`
	ExpectedBytes  int64    `json:"expected_bytes,omitempty"`
	ActualBytes    int64    `json:"actual_bytes,omitempty"`
	ExpectedSHA256 string   `json:"expected_sha256,omitempty"`
	ActualSHA256   string   `json:"actual_sha256,omitempty"`
	Errors         []string `json:"errors,omitempty"`
}

type snapshotLifecycleIndexDiffReport struct {
	OK               bool                               `json:"ok"`
	OldIndex         string                             `json:"old_index"`
	NewIndex         string                             `json:"new_index"`
	OldBundles       int                                `json:"old_bundles"`
	NewBundles       int                                `json:"new_bundles"`
	AddedBundles     []string                           `json:"added_bundles,omitempty"`
	RemovedBundles   []string                           `json:"removed_bundles,omitempty"`
	ChangedBundles   []snapshotLifecycleIndexBundleDiff `json:"changed_bundles,omitempty"`
	ValidationErrors []string                           `json:"validation_errors,omitempty"`
}

type snapshotLifecycleIndexBundleDiff struct {
	Bundle          string                               `json:"bundle"`
	ArtifactChanges []snapshotLifecycleIndexArtifactDiff `json:"artifact_changes,omitempty"`
	DecisionChanged bool                                 `json:"decision_changed,omitempty"`
	OldDecision     string                               `json:"old_decision,omitempty"`
	NewDecision     string                               `json:"new_decision,omitempty"`
}

type snapshotLifecycleIndexArtifactDiff struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Change    string `json:"change"`
	OldBytes  int64  `json:"old_bytes,omitempty"`
	NewBytes  int64  `json:"new_bytes,omitempty"`
	OldSHA256 string `json:"old_sha256,omitempty"`
	NewSHA256 string `json:"new_sha256,omitempty"`
}

type snapshotLifecycleIndexPublishReport struct {
	OK               bool                                 `json:"ok"`
	DryRun           bool                                 `json:"dry_run"`
	Published        bool                                 `json:"published"`
	IndexFile        string                               `json:"index_file"`
	PublishURL       string                               `json:"publish_url,omitempty"`
	ReceiptFile      string                               `json:"receipt_file,omitempty"`
	Method           string                               `json:"method,omitempty"`
	Status           string                               `json:"status,omitempty"`
	Response         string                               `json:"response,omitempty"`
	Payload          snapshotLifecycleIndexPublishPayload `json:"payload"`
	ValidationErrors []string                             `json:"validation_errors,omitempty"`
}

type snapshotLifecycleIndexPublishReceipt struct {
	Kind          string                               `json:"kind"`
	SchemaVersion int                                  `json:"schema_version"`
	GeneratedAt   string                               `json:"generated_at"`
	IndexFile     string                               `json:"index_file"`
	PublishURL    string                               `json:"publish_url"`
	Method        string                               `json:"method"`
	Status        string                               `json:"status"`
	Response      string                               `json:"response,omitempty"`
	PayloadSHA256 string                               `json:"payload_sha256"`
	Payload       snapshotLifecycleIndexPublishPayload `json:"payload"`
}

type snapshotLifecycleIndexPublishReceiptVerifyReport struct {
	OK                    bool                                 `json:"ok"`
	ReceiptFile           string                               `json:"receipt_file"`
	IndexFile             string                               `json:"index_file"`
	ReceiptKind           string                               `json:"receipt_kind"`
	ReceiptGeneratedAt    string                               `json:"receipt_generated_at,omitempty"`
	ReceiptIndexFile      string                               `json:"receipt_index_file,omitempty"`
	ReceiptStatus         string                               `json:"receipt_status,omitempty"`
	ReceiptPayloadSHA256  string                               `json:"receipt_payload_sha256,omitempty"`
	ExpectedPayloadSHA256 string                               `json:"expected_payload_sha256,omitempty"`
	ReceiptPayload        snapshotLifecycleIndexPublishPayload `json:"receipt_payload"`
	ExpectedPayload       snapshotLifecycleIndexPublishPayload `json:"expected_payload"`
	ValidationErrors      []string                             `json:"validation_errors,omitempty"`
}

type snapshotLifecycleIndexPublishDriftReport struct {
	OK                        bool                                 `json:"ok"`
	Drift                     bool                                 `json:"drift"`
	IndexFile                 string                               `json:"index_file"`
	PublishedURL              string                               `json:"published_url,omitempty"`
	Method                    string                               `json:"method,omitempty"`
	Status                    string                               `json:"status,omitempty"`
	RecommendedPublishCommand string                               `json:"recommended_publish_command,omitempty"`
	LocalPayload              snapshotLifecycleIndexPublishPayload `json:"local_payload"`
	PublishedPayload          snapshotLifecycleIndexPublishPayload `json:"published_payload"`
	Differences               []string                             `json:"differences,omitempty"`
	ValidationErrors          []string                             `json:"validation_errors,omitempty"`
}

type snapshotLifecycleIndexPublishFreshnessReport struct {
	OK               bool                                 `json:"ok"`
	Fresh            bool                                 `json:"fresh"`
	PublishedURL     string                               `json:"published_url,omitempty"`
	Method           string                               `json:"method,omitempty"`
	Status           string                               `json:"status,omitempty"`
	GeneratedAt      string                               `json:"generated_at,omitempty"`
	CheckedAt        string                               `json:"checked_at"`
	MaxAgeSeconds    int64                                `json:"max_age_seconds"`
	AgeSeconds       int64                                `json:"age_seconds,omitempty"`
	PublishedPayload snapshotLifecycleIndexPublishPayload `json:"published_payload"`
	ValidationErrors []string                             `json:"validation_errors,omitempty"`
}

type publishedBackupRepairClosureBundleManifest struct {
	Kind              string                                       `json:"kind"`
	SchemaVersion     int                                          `json:"schema_version"`
	ContextDBVersion  string                                       `json:"contextdb_version"`
	GeneratedAt       string                                       `json:"generated_at"`
	BundleDir         string                                       `json:"bundle_dir"`
	ManifestFile      string                                       `json:"manifest_file,omitempty"`
	OK                bool                                         `json:"ok"`
	RequiredArtifacts int                                          `json:"required_artifacts"`
	PresentArtifacts  int                                          `json:"present_artifacts"`
	MissingArtifacts  int                                          `json:"missing_artifacts"`
	TotalBytes        int64                                        `json:"total_bytes,omitempty"`
	Artifacts         []publishedBackupRepairClosureBundleArtifact `json:"artifacts"`
	ValidationErrors  []string                                     `json:"validation_errors,omitempty"`
}

type publishedBackupRepairClosureBundleArtifact struct {
	Step           int    `json:"step"`
	Name           string `json:"name"`
	Purpose        string `json:"purpose"`
	Path           string `json:"path"`
	Exists         bool   `json:"exists"`
	Bytes          int64  `json:"bytes,omitempty"`
	ChecksumSHA256 string `json:"checksum_sha256,omitempty"`
}

type publishedBackupRepairClosureBundleVerifyReport struct {
	Kind             string                                             `json:"kind"`
	SchemaVersion    int                                                `json:"schema_version"`
	ContextDBVersion string                                             `json:"contextdb_version"`
	VerifiedAt       string                                             `json:"verified_at"`
	ManifestFile     string                                             `json:"manifest_file"`
	BundleDir        string                                             `json:"bundle_dir"`
	OK               bool                                               `json:"ok"`
	Artifacts        []publishedBackupRepairClosureBundleVerifyArtifact `json:"artifacts"`
	ValidationErrors []string                                           `json:"validation_errors,omitempty"`
}

type publishedBackupRepairClosureBundleVerifyArtifact struct {
	Step             int      `json:"step"`
	Name             string   `json:"name"`
	Purpose          string   `json:"purpose"`
	Path             string   `json:"path"`
	Exists           bool     `json:"exists"`
	ExpectedBytes    int64    `json:"expected_bytes,omitempty"`
	ActualBytes      int64    `json:"actual_bytes,omitempty"`
	ExpectedSHA256   string   `json:"expected_sha256,omitempty"`
	ActualSHA256     string   `json:"actual_sha256,omitempty"`
	ValidationErrors []string `json:"validation_errors,omitempty"`
}

type snapshotLifecycleIndexPublishPayload struct {
	Kind             string                                       `json:"kind"`
	SchemaVersion    int                                          `json:"schema_version"`
	IndexFile        string                                       `json:"index_file"`
	GeneratedAt      string                                       `json:"generated_at"`
	ContextDBVersion string                                       `json:"contextdb_version"`
	Dir              string                                       `json:"dir"`
	Namespace        string                                       `json:"namespace,omitempty"`
	Keep             int                                          `json:"keep"`
	TotalBundles     int                                          `json:"total_bundles"`
	KeepBundles      int                                          `json:"keep_bundles"`
	PruneableBundles int                                          `json:"pruneable_bundles"`
	Bundles          []snapshotLifecycleIndexPublishBundleSummary `json:"bundles"`
}

type snapshotLifecycleIndexPublishBundleSummary struct {
	Namespace      string `json:"namespace"`
	CreatedAt      string `json:"created_at"`
	Summary        string `json:"summary"`
	Promoted       bool   `json:"promoted"`
	Decision       string `json:"decision"`
	ArtifactCount  int    `json:"artifact_count"`
	ExistingBytes  int64  `json:"existing_bytes,omitempty"`
	IndexedSHA256s int    `json:"indexed_sha256s,omitempty"`
}
