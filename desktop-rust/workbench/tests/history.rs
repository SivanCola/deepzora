use deepzora_workbench_state::{HistoryWindow, PAGE_SIZE, RESIDENT_PAGES};

#[test]
fn baseline_window_keeps_three_pages_of_32_and_stops_following_on_small_scroll() {
    let mut window = HistoryWindow::new(300);
    assert_eq!(window.resident_items(), RESIDENT_PAGES * PAGE_SIZE);
    assert!(window.follow());
    // Small upward scroll stops following without moving the resident window.
    window.small_scroll_up(250);
    assert!(!window.follow());
    assert_eq!(window.anchor_item(), 250);
    window.set_total_items(340);
    assert!(!window.follow());
    assert_eq!(window.page_count(), RESIDENT_PAGES);
    window.jump_to_bottom();
    assert!(window.follow());
    assert_eq!(window.anchor_item(), 339);
}

#[test]
fn bidirectional_paging_loads_newer_page_and_recycles_older_pages() {
    let mut window = HistoryWindow::new(200);
    let tail_first = window.first_page();
    let reading_anchor = window.anchor_item();
    let older = window.load_older_page().expect("older page exists");
    assert_eq!(older.loaded_page + 1, tail_first);
    assert_eq!(
        older.anchor_item, reading_anchor,
        "reading position stays anchored while older page loads"
    );
    assert_eq!(
        window.page_count(),
        RESIDENT_PAGES,
        "resident budget stays 3 pages"
    );
    assert!(!window.follow());
    let newer = window.load_newer_page().expect("newer page exists");
    assert_eq!(newer.evicted_page, Some(older.loaded_page));
    assert_eq!(window.page_count(), RESIDENT_PAGES);
    // At the tail the window resumes following.
    while window.load_newer_page().is_some() {}
    assert!(window.follow());
}
