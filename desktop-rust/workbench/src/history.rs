//! Baseline transcript windowing contract: 3 resident pages of 32 items.
pub const PAGE_SIZE: usize = 32;
pub const RESIDENT_PAGES: usize = 3;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PagingResult {
    pub loaded_page: usize,
    pub evicted_page: Option<usize>,
    pub anchor_item: usize,
}

/// Sliding window over a bounded transcript history. Pages are indexed from 0
/// (oldest). The resident window keeps at most RESIDENT_PAGES pages.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HistoryWindow {
    total_items: usize,
    first_page: usize,
    page_count: usize,
    anchor_item: usize,
    follow: bool,
}

impl Default for HistoryWindow {
    fn default() -> Self {
        Self::new(0)
    }
}

impl HistoryWindow {
    pub fn new(total_items: usize) -> Self {
        let total_pages = total_items.div_ceil(PAGE_SIZE);
        let page_count = total_pages.min(RESIDENT_PAGES);
        let first_page = total_pages.saturating_sub(page_count);
        Self {
            total_items,
            first_page,
            page_count,
            anchor_item: total_items.saturating_sub(1),
            follow: true,
        }
    }

    pub fn total_items(&self) -> usize {
        self.total_items
    }

    pub fn first_page(&self) -> usize {
        self.first_page
    }

    pub fn page_count(&self) -> usize {
        self.page_count
    }

    pub fn resident_items(&self) -> usize {
        self.page_count * PAGE_SIZE
    }

    pub fn follow(&self) -> bool {
        self.follow
    }

    pub fn anchor_item(&self) -> usize {
        self.anchor_item
    }

    pub fn set_total_items(&mut self, total: usize) {
        let old_total = self.total_items;
        self.total_items = total;
        let total_pages = total.div_ceil(PAGE_SIZE);
        if total_pages == 0 {
            self.first_page = 0;
            self.page_count = 0;
            self.anchor_item = 0;
            self.follow = true;
            return;
        }
        if self.follow || total < old_total {
            self.first_page = total_pages.saturating_sub(RESIDENT_PAGES);
            self.page_count = total_pages.min(RESIDENT_PAGES);
            self.anchor_item = total.saturating_sub(1);
        } else {
            self.page_count = self.page_count.min(total_pages).max(1);
            if self.first_page + self.page_count > total_pages {
                self.first_page = total_pages.saturating_sub(self.page_count);
            }
        }
    }

    /// User scrolled up by a small amount: stop following the tail while
    /// preserving the current reading anchor.
    pub fn small_scroll_up(&mut self, item: usize) {
        self.follow = false;
        self.anchor_item = item.min(self.total_items.saturating_sub(1));
    }

    /// Explicit jump to the tail resumes following.
    pub fn jump_to_bottom(&mut self) {
        let total_pages = self.total_items.div_ceil(PAGE_SIZE);
        self.page_count = total_pages.min(RESIDENT_PAGES);
        self.first_page = total_pages.saturating_sub(self.page_count);
        self.anchor_item = self.total_items.saturating_sub(1);
        self.follow = true;
    }

    /// Load the page immediately before the resident window, preserving the
    /// reading anchor and evicting the newest resident page when over budget.
    pub fn load_older_page(&mut self) -> Option<PagingResult> {
        if self.first_page == 0 || self.page_count == 0 {
            return None;
        }
        let loaded = self.first_page - 1;
        let anchor = self.anchor_item.max(loaded * PAGE_SIZE);
        self.first_page = loaded;
        if self.page_count < RESIDENT_PAGES {
            self.page_count += 1;
        }
        let mut evicted = None;
        if self.page_count > RESIDENT_PAGES {
            // Defensive: keep the newest page while pinning the reading anchor
            // in the oldest retained page.
            evicted = Some(self.first_page + self.page_count - 1);
            self.page_count = RESIDENT_PAGES;
        }
        self.anchor_item = anchor;
        self.follow = false;
        Some(PagingResult {
            loaded_page: loaded,
            evicted_page: evicted,
            anchor_item: anchor,
        })
    }

    /// Load the next newer page. At the tail the window follows again.
    pub fn load_newer_page(&mut self) -> Option<PagingResult> {
        let total_pages = self.total_items.div_ceil(PAGE_SIZE);
        if self.page_count == 0 || self.first_page + self.page_count >= total_pages {
            return None;
        }
        let loaded = self.first_page + self.page_count;
        let evicted = if self.page_count >= RESIDENT_PAGES {
            let old = self.first_page;
            self.first_page += 1;
            Some(old)
        } else {
            self.page_count += 1;
            None
        };
        let at_tail = self.first_page + self.page_count >= total_pages;
        self.follow = at_tail;
        if at_tail {
            self.anchor_item = self.total_items.saturating_sub(1);
        }
        Some(PagingResult {
            loaded_page: loaded,
            evicted_page: evicted,
            anchor_item: self.anchor_item,
        })
    }
}
