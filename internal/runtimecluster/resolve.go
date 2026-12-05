package runtimecluster

import (
	"strings"

	"github.com/LiteyukiStudio/devops/internal/model"
	"gorm.io/gorm"
)

const ScopeGlobal = "global"

// ResolveForTarget is the only resolver for the runtime cluster a deployment
// target (or another workload owner storing a cluster reference) runs on.
//
// A non-empty clusterID must reference an active cluster. An empty clusterID
// means the platform default: the active global cluster marked as default, or
// the earliest created active global cluster when none is marked. Project and
// user scoped clusters are never chosen implicitly; they must be selected
// explicitly. It returns gorm.ErrRecordNotFound when no cluster applies.
//
// Each call issues exactly one query on a fresh statement, so callers may pass
// any *gorm.DB without leaking conditions between lookups.
func ResolveForTarget(db *gorm.DB, clusterID string) (model.RuntimeCluster, error) {
	var cluster model.RuntimeCluster
	query := ActiveScope(db.Session(&gorm.Session{NewDB: true}).Model(&model.RuntimeCluster{}))
	if clusterID = strings.TrimSpace(clusterID); clusterID != "" {
		err := query.Where("id = ?", clusterID).Take(&cluster).Error
		return cluster, err
	}
	err := query.
		Where("scope = ?", ScopeGlobal).
		Order("is_default desc").
		Order("created_at asc").
		Order("id asc").
		Take(&cluster).Error
	return cluster, err
}

// ResolveForTargets resolves a batch of deployment-target cluster references in
// at most two queries (one IN query for explicit IDs and one default global
// cluster lookup when an empty reference is present). Keys in the returned map
// are trimmed cluster IDs (including "" for the platform default). Missing or
// inactive clusters are omitted from the map instead of returning
// gorm.ErrRecordNotFound.
func ResolveForTargets(db *gorm.DB, clusterIDs []string) (map[string]model.RuntimeCluster, error) {
	resolved := make(map[string]model.RuntimeCluster)
	if len(clusterIDs) == 0 {
		return resolved, nil
	}

	seen := make(map[string]struct{}, len(clusterIDs))
	explicitIDs := make([]string, 0, len(clusterIDs))
	needDefault := false
	for _, raw := range clusterIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			needDefault = true
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		explicitIDs = append(explicitIDs, id)
	}

	if len(explicitIDs) > 0 {
		var clusters []model.RuntimeCluster
		if err := ActiveScope(db.Session(&gorm.Session{NewDB: true}).Model(&model.RuntimeCluster{})).
			Where("id in ?", explicitIDs).
			Find(&clusters).Error; err != nil {
			return nil, err
		}
		for _, cluster := range clusters {
			resolved[cluster.ID] = cluster
		}
	}

	if needDefault {
		defaultCluster, err := ResolveForTarget(db, "")
		if err == nil {
			resolved[""] = defaultCluster
		} else if err != gorm.ErrRecordNotFound {
			return nil, err
		}
	}

	return resolved, nil
}
