import { DeferBlockBehavior, DeferBlockState, TestBed } from '@angular/core/testing';
import { RepositoryList } from './repository-list';

describe('the list of the repositories', () => {
  it('says that it cannot be loaded when the code of its grid is not there', async () => {
    TestBed.configureTestingModule({ deferBlockBehavior: DeferBlockBehavior.Manual });
    const fixture = TestBed.createComponent(RepositoryList);
    fixture.componentRef.setInput('settings', []);
    fixture.componentRef.setInput('admin', false);
    await fixture.whenStable();

    const [grid] = await fixture.getDeferBlocks();
    await grid.render(DeferBlockState.Error);

    const alert = (fixture.nativeElement as HTMLElement).querySelector('[role="alert"]')!;
    expect(alert.textContent).toContain('The list cannot be loaded.');
  });
});
