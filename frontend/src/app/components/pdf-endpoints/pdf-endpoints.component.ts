import { CommonModule } from '@angular/common';
import { Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { toSignal } from '@angular/core/rxjs-interop';
import { EMPTY, Subject, catchError, map, startWith, switchMap, tap } from 'rxjs';
import { MatButtonModule } from '@angular/material/button';
import { MatCardModule } from '@angular/material/card';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatDividerModule } from '@angular/material/divider';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatListModule } from '@angular/material/list';
import { MatProgressSpinnerModule } from '@angular/material/progress-spinner';
import { IngestResult, PDFSummaryResult, QuizService, StoredPDF } from '../../services/quiz.service';

@Component({
  selector: 'app-pdf-endpoints',
  standalone: true,
  imports: [
    CommonModule,
    FormsModule,
    MatButtonModule,
    MatCardModule,
    MatCheckboxModule,
    MatDividerModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatListModule,
    MatProgressSpinnerModule,
  ],
  templateUrl: './pdf-endpoints.component.html',
  styleUrl: './pdf-endpoints.component.scss',
})
export class PdfEndpointsComponent {
  private readonly quizService = inject(QuizService);

  readonly error = signal('');
  readonly isLoading = signal(false);
  readonly ingestLoading = signal(false);
  readonly selectedPdfNames = signal<string[]>([]);
  readonly selectedFiles = signal<File[]>([]);
  readonly ingestResult = signal<IngestResult | null>(null);
  readonly summaryResult = signal<PDFSummaryResult | null>(null);

  model = 'gpt-4.1-mini';
  apiKey = '';

  private readonly reloadTrigger$ = new Subject<void>();

  readonly pdfs = toSignal(
    this.reloadTrigger$.pipe(
      startWith(null),
      switchMap(() =>
        this.quizService.getPdfs().pipe(
          map((pdfs) => Array.isArray(pdfs) ? pdfs : []),
          catchError(() => EMPTY)
        )
      )
    ),
    { initialValue: [] as StoredPDF[] }
  );

  readonly pdfCount = computed(() => this.pdfs().length);
  readonly selectedCount = computed(() => this.selectedPdfNames().length);

  reload(): void {
    this.reloadTrigger$.next();
  }

  togglePdfSelection(pdfName: string, checked: boolean): void {
    const current = new Set(this.selectedPdfNames());
    if (checked) {
      current.add(pdfName);
    } else {
      current.delete(pdfName);
    }
    this.selectedPdfNames.set(Array.from(current));
  }

  isSelected(pdfName: string): boolean {
    return this.selectedPdfNames().includes(pdfName);
  }

  selectAll(): void {
    this.selectedPdfNames.set(this.pdfs().map((pdf) => pdf.name));
  }

  clearSelection(): void {
    this.selectedPdfNames.set([]);
  }

  onFilesSelected(event: Event): void {
    const input = event.target as HTMLInputElement;
    this.selectedFiles.set(input.files ? Array.from(input.files) : []);
  }

  ingestSelectedFiles(): void {
    if (this.selectedFiles().length === 0) {
      this.error.set('Bitte mindestens eine PDF-Datei auswählen.');
      return;
    }

    this.error.set('');
    this.ingestResult.set(null);
    this.ingestLoading.set(true);

    this.quizService.ingestPdfs(this.selectedFiles(), this.apiKey).pipe(
      tap((result) => {
        this.ingestResult.set(result);
        this.ingestLoading.set(false);
        this.selectedFiles.set([]);
        this.reload();
      }),
      catchError((err: Error) => {
        this.error.set(err.message);
        this.ingestLoading.set(false);
        return EMPTY;
      })
    ).subscribe();
  }

  summarize(): void {
    this.error.set('');
    this.summaryResult.set(null);
    this.isLoading.set(true);

    this.quizService.summarizePdfs(this.model, this.apiKey, this.selectedPdfNames()).pipe(
      tap((result) => {
        this.summaryResult.set(result);
        this.isLoading.set(false);
      }),
      catchError((err: Error) => {
        this.error.set(err.message);
        this.isLoading.set(false);
        return EMPTY;
      })
    ).subscribe();
  }

  trackByName(_: number, pdf: StoredPDF): string {
    return pdf.name;
  }
}