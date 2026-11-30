package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fn-lx-player/pkg/audioprobe"
	"fn-lx-player/pkg/downloader"
	"fn-lx-player/pkg/fslock"
	"fn-lx-player/pkg/namefmt"
	"fn-lx-player/pkg/nas"
)

var (
	errLiveCollision = errors.New("原版文件名已被占用，现场录音仍在原处")
	errLiveBusy      = errors.New("曲库正在处理其他任务，现场录音仍在原处，请稍后重试")
)

func sameLiveFile(want, current os.FileInfo) bool {
	return current.Mode().IsRegular() && os.SameFile(want, current) &&
		want.Size() == current.Size() && want.ModTime().Equal(current.ModTime())
}

func checkLiveFile(path string, want os.FileInfo) error {
	real, err := nas.ResolveSafePath(path)
	if err != nil {
		if errors.Is(err, nas.ErrPathNotFound) {
			return errLiveChanged
		}
		return err
	}
	current, err := os.Lstat(path)
	if real != path || err != nil || !sameLiveFile(want, current) {
		return errLiveChanged
	}
	return nil
}

func replaceLiveFile(ctx context.Context, preview livePreview, song downloader.SongPayload,
	stageDownload func(context.Context, downloader.SongPayload, string) (*downloader.SongResult, error),
) (liveReplaceResult, error) {
	if err := checkLiveFile(preview.path, preview.file); err != nil {
		return liveReplaceResult{}, err
	}
	parent := filepath.Dir(preview.path)
	stageDir, err := os.MkdirTemp(parent, ".live-replace-")
	if err != nil {
		return liveReplaceResult{}, errors.New("无法在曲目目录暂存原版，请检查目录写入权限与空间")
	}
	defer os.RemoveAll(stageDir)
	staged, err := stageDownload(ctx, song, stageDir)
	if err != nil || staged == nil || staged.Status != "success" {
		if ctx.Err() != nil {
			return liveReplaceResult{}, ctx.Err()
		}
		// The underlying error can contain a signed URL. Keep it out of the API reply.
		return liveReplaceResult{}, errors.New("原版下载或文件校验失败，现场录音仍在原处")
	}
	stagedPath := filepath.Clean(staged.Path)
	if filepath.Dir(stagedPath) != stageDir {
		return liveReplaceResult{}, errors.New("原版暂存路径异常，现场录音仍在原处")
	}
	stagedFile, err := os.Lstat(stagedPath)
	if err != nil || !stagedFile.Mode().IsRegular() {
		return liveReplaceResult{}, errors.New("原版没有完整落盘，现场录音仍在原处")
	}
	after, err := audioprobe.Probe(stagedPath)
	expected := float64(song.Duration)
	if err != nil || after.Size <= 0 || after.Container == "" || after.DurationSec <= 0 ||
		expected <= 0 || math.Abs(after.DurationSec-expected) > math.Max(8, expected*0.12) {
		return liveReplaceResult{}, errors.New("原版音频时长或格式校验失败，现场录音仍在原处")
	}
	if err := ctx.Err(); err != nil {
		return liveReplaceResult{}, err
	}

	// The slow media request is outside the exclusive section. Recheck the
	// original inode and fingerprint after it completes, before touching it.
	release, err := fslock.TryExclusive(2 * time.Second)
	if err != nil {
		return liveReplaceResult{}, errLiveBusy
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return liveReplaceResult{}, err
	}
	if err := checkLiveFile(preview.path, preview.file); err != nil {
		return liveReplaceResult{}, err
	}
	if err := checkLiveFile(stagedPath, stagedFile); err != nil {
		return liveReplaceResult{}, err
	}

	filename := filepath.Base(stagedPath)
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	// Existing timed lyrics can be for a different recording. Keep sidecars
	// untouched, and choose a distinct stem if the new song would pick one up.
	if _, err := os.Lstat(filepath.Join(parent, base+".lrc")); err == nil {
		filename = namefmt.Clamp(base, namefmt.MaxBaseBytes-len(" (原版)")) + " (原版)" + ext
		if _, err := os.Lstat(filepath.Join(parent, strings.TrimSuffix(filename, ext)+".lrc")); !os.IsNotExist(err) {
			return liveReplaceResult{}, errLiveCollision
		}
	} else if !os.IsNotExist(err) {
		return liveReplaceResult{}, errLiveCollision
	}
	finalPath := filepath.Join(parent, filename)
	if finalPath != preview.path {
		if _, err := os.Lstat(finalPath); !os.IsNotExist(err) {
			return liveReplaceResult{}, errLiveCollision
		}
	}

	backup, err := backupLiveFile(preview.path, preview.file)
	if err != nil {
		log.Printf("[LIVE] 保留现场原文件失败：%v", err)
		return liveReplaceResult{}, errors.New("无法为现场录音创建备份，替换已取消")
	}
	if err := installLiveRelease(stagedPath, finalPath, preview.path, preview.file, stagedFile); err != nil {
		if originalErr := checkLiveFile(preview.path, preview.file); originalErr == nil {
			_ = os.Remove(backup)
			_ = os.Remove(filepath.Dir(backup))
			return liveReplaceResult{}, err
		}
		return liveReplaceResult{}, fmt.Errorf("%w。原录音备份：%s", err, backup)
	}
	return liveReplaceResult{
		OK: true, Path: finalPath, BackupPath: backup, Before: preview.before, After: after,
		Tier: song.Quality, Note: "已换成原唱发行版，现场录音已备份",
	}, nil
}

// Back up the authorized inode to a private directory on the same volume.
// Hard links never overwrite user files and preserve the original bytes/tags.
func backupLiveFile(path string, original os.FileInfo) (string, error) {
	trash := filepath.Join(filepath.Dir(path), ".tidy_trash")
	if err := os.Mkdir(trash, 0o755); err != nil && !os.IsExist(err) {
		return "", err
	}
	real, err := nas.ResolveSafePath(trash)
	if err != nil || real != trash {
		return "", errors.New("回收站不是曲目目录中的普通目录")
	}
	dir, err := os.MkdirTemp(trash, "live-")
	if err != nil {
		return "", err
	}
	backup := filepath.Join(dir, filepath.Base(path))
	if err := os.Link(path, backup); err != nil {
		_ = os.Remove(dir)
		return "", err
	}
	fi, err := os.Lstat(backup)
	if err != nil || !sameLiveFile(original, fi) {
		_ = os.Remove(backup)
		_ = os.Remove(dir)
		return "", errLiveChanged
	}
	return backup, nil
}

func installLiveRelease(staged, final, original string, originalFile, stagedFile os.FileInfo) error {
	if err := checkLiveFile(original, originalFile); err != nil {
		return err
	}
	if final == original {
		if err := os.Rename(staged, final); err != nil {
			return errors.New("无法保存原版文件，现场录音仍在原处")
		}
		return nil
	}
	if err := os.Link(staged, final); err != nil {
		if os.IsExist(err) {
			return errLiveCollision
		}
		return errors.New("无法保存原版文件，现场录音仍在原处")
	}
	// The new file already exists and the original has a verified backup. If
	// removing the old name fails, roll back only our own new directory entry.
	if err := checkLiveFile(original, originalFile); err != nil {
		removeOwnLiveLink(final, stagedFile)
		return err
	}
	if err := os.Remove(original); err != nil {
		removeOwnLiveLink(final, stagedFile)
		return errors.New("无法移动现场录音，替换已取消")
	}
	return nil
}

func removeOwnLiveLink(path string, staged os.FileInfo) {
	if fi, err := os.Lstat(path); err == nil && sameLiveFile(staged, fi) {
		_ = os.Remove(path)
	}
}
