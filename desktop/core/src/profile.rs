use crate::url_rules::{normalize_profile_url, UrlError};
use serde::{Deserialize, Serialize};
use std::path::{Path, PathBuf};
use thiserror::Error;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Profile {
    pub id: String,
    pub name: String,
    pub origin: String,
}

#[derive(Debug, Error)]
pub enum ProfileError {
    #[error(transparent)]
    Url(#[from] UrlError),
    #[error("a profile for this URL already exists")]
    Duplicate,
    #[error("profile not found")]
    NotFound,
    #[error("storage error: {0}")]
    Io(String),
}

/// JSON file holding profiles only. Credentials are never stored here.
pub struct ProfileStore {
    path: PathBuf,
    profiles: Vec<Profile>,
}

impl ProfileStore {
    pub fn load(path: &Path) -> Result<Self, ProfileError> {
        let profiles = match std::fs::read(path) {
            Ok(bytes) => serde_json::from_slice(&bytes).map_err(|e| ProfileError::Io(e.to_string()))?,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Vec::new(),
            Err(e) => return Err(ProfileError::Io(e.to_string())),
        };
        Ok(Self { path: path.to_path_buf(), profiles })
    }

    pub fn list(&self) -> &[Profile] {
        &self.profiles
    }

    pub fn get(&self, id: &str) -> Option<&Profile> {
        self.profiles.iter().find(|p| p.id == id)
    }

    pub fn add(&mut self, name: &str, url: &str) -> Result<Profile, ProfileError> {
        let origin = normalize_profile_url(url)?;
        if self.profiles.iter().any(|p| p.origin == origin) {
            return Err(ProfileError::Duplicate);
        }
        let name = name.trim();
        let profile = Profile {
            id: next_id(&self.profiles),
            name: if name.is_empty() { origin.clone() } else { name.to_string() },
            origin,
        };
        self.profiles.push(profile.clone());
        self.save()?;
        Ok(profile)
    }

    pub fn remove(&mut self, id: &str) -> Result<(), ProfileError> {
        let before = self.profiles.len();
        self.profiles.retain(|p| p.id != id);
        if self.profiles.len() == before {
            return Err(ProfileError::NotFound);
        }
        self.save()
    }

    fn save(&self) -> Result<(), ProfileError> {
        if let Some(dir) = self.path.parent() {
            std::fs::create_dir_all(dir).map_err(|e| ProfileError::Io(e.to_string()))?;
        }
        let data = serde_json::to_vec_pretty(&self.profiles).map_err(|e| ProfileError::Io(e.to_string()))?;
        // Write then rename so a crash never leaves a half written file.
        let tmp = self.path.with_extension("tmp");
        std::fs::write(&tmp, data).map_err(|e| ProfileError::Io(e.to_string()))?;
        std::fs::rename(&tmp, &self.path).map_err(|e| ProfileError::Io(e.to_string()))
    }
}

fn next_id(existing: &[Profile]) -> String {
    let max = existing
        .iter()
        .filter_map(|p| p.id.strip_prefix('p').and_then(|n| n.parse::<u64>().ok()))
        .max()
        .unwrap_or(0);
    format!("p{}", max + 1)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn add_list_remove_persist() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("sub/profiles.json");
        let mut s = ProfileStore::load(&path).unwrap();
        assert!(s.list().is_empty());
        let a = s.add("Prod", "https://lr.example.com/x").unwrap();
        assert_eq!(a.origin, "https://lr.example.com");
        let b = s.add("", "http://localhost:8080").unwrap();
        assert_eq!(b.name, "http://localhost:8080");
        assert!(matches!(s.add("dup", "https://lr.example.com"), Err(ProfileError::Duplicate)));
        assert!(matches!(s.add("bad", "http://example.com"), Err(ProfileError::Url(_))));

        let mut again = ProfileStore::load(&path).unwrap();
        assert_eq!(again.list().len(), 2);
        again.remove(&a.id).unwrap();
        assert!(matches!(again.remove(&a.id), Err(ProfileError::NotFound)));
        let c = again.add("New", "https://other.example.com").unwrap();
        assert_ne!(c.id, b.id);
        assert_eq!(ProfileStore::load(&path).unwrap().list().len(), 2);
    }

    #[test]
    fn corrupt_file_is_an_error() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("p.json");
        std::fs::write(&path, b"{nope").unwrap();
        assert!(matches!(ProfileStore::load(&path), Err(ProfileError::Io(_))));
    }
}
