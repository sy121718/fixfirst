package articlelib

import (
	"errors"
	"os"
	"strings"
	"sync"

	"mygo-seo/internal/localcfg"
)

// SecretStore 把渠道凭据与普通配置分离；Get 仅供实际适配器使用。
type SecretStore interface {
	Put(ref, value string) error
	Get(ref string) (string, error)
	Configured(ref string) (bool, error)
}

// FileSecretStore 将凭据放在本机独立的 0600 文件中。
type FileSecretStore struct{ cfg *localcfg.Store }

const secretFile = "secrets.json"

// 同一进程内多个仓储实例共享锁，避免读改写丢失其他条目。
var secretMu sync.Mutex

// NewFileSecretStore 使用指定的本机配置目录。
func NewFileSecretStore(cfg *localcfg.Store) *FileSecretStore {
	return &FileSecretStore{cfg: cfg}
}

// Put 原子写入单个凭据；空值表示删除。
func (s *FileSecretStore) Put(ref, value string) error {
	if strings.TrimSpace(ref) == "" {
		return errors.New("凭据引用不能为空")
	}
	secretMu.Lock()
	defer secretMu.Unlock()
	secrets, err := s.load()
	if err != nil {
		return err
	}
	if value == "" {
		delete(secrets, ref)
	} else {
		secrets[ref] = value
	}
	if err := s.cfg.Save(secretFile, secrets); err != nil {
		return errors.New("保存本地凭据失败")
	}
	return nil
}

// Get 按引用读取凭据，未配置时返回错误。
func (s *FileSecretStore) Get(ref string) (string, error) {
	secretMu.Lock()
	defer secretMu.Unlock()
	secrets, err := s.load()
	if err != nil {
		return "", err
	}
	if v := secrets[ref]; v != "" {
		return v, nil
	}
	return "", errors.New("未配置凭据")
}

// Configured 仅返回凭据是否存在，不向界面回显凭据值。
func (s *FileSecretStore) Configured(ref string) (bool, error) {
	secretMu.Lock()
	defer secretMu.Unlock()
	secrets, err := s.load()
	return secrets[ref] != "", err
}

func (s *FileSecretStore) load() (map[string]string, error) {
	secrets := map[string]string{}
	info, err := os.Lstat(s.cfg.Path(secretFile))
	if errors.Is(err, os.ErrNotExist) {
		return secrets, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, errors.New("本地凭据文件不可读或权限不是 0600")
	}
	if err := s.cfg.Load(secretFile, &secrets); err != nil || secrets == nil {
		return nil, errors.New("读取本地凭据失败")
	}
	return secrets, nil
}
