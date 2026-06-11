import { Injectable } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';
import { map } from 'rxjs/operators';

export interface Chapter {
  id: number;
  title: string;
  source_name: string;
  question_count: number;
}

export interface QuizQuestion {
  question: string;
  quiz_type: 'single' | 'multiple';
  options: string[];
  correct_options: number[];
  answer: string;
}

export interface QuizResult {
  correct_count: number;
  total_count: number;
  results: Array<{
    index: number;
    question: string;
    user_answer: number[];
    correct_answer: number[];
    is_correct: boolean;
    options: string[];
    quiz_type: string;
  }>;
}

export interface StoredPDF {
  name: string;
  size: number;
  updated_at: string;
}

export interface PDFSummary {
  name: string;
  summary: string;
}

export interface PDFSummaryResult {
  requested_count: number;
  processed_count: number;
  summaries: PDFSummary[];
  issues: Array<{
    file: string;
    stage: string;
    message: string;
  }>;
}

export interface IngestResult {
  processed_files: number;
  successful_files: number;
  failed_files: number;
  error_count: number;
  issues: Array<{
    file: string;
    stage: string;
    message: string;
  }>;
  total_chunks: number;
}

@Injectable({ providedIn: 'root' })
export class QuizService {

  private apiUrl = 'http://localhost:8080/api';

  constructor(private http: HttpClient) {}

  uploadFiles(files: File[], model: string, apiKey: string): Observable<unknown> {
    const formData = new FormData();
    for (const file of files) {
      formData.append('files', file, file.name);
    }
    formData.append('model', model);
    if (apiKey.trim()) {
      formData.append('api_key', apiKey.trim());
    }
    return this.http.post(`${this.apiUrl}/upload`, formData);
  }

  getChapters(): Observable<Chapter[]> {
    return this.http.get<Chapter[]>(`${this.apiUrl}/chapters`);
  }

  ingestPdfs(files: File[], apiKey: string): Observable<IngestResult> {
    const formData = new FormData();
    for (const file of files) {
      formData.append('files', file, file.name);
    }
    if (apiKey.trim()) {
      formData.append('api_key', apiKey.trim());
    }
    return this.http.post<IngestResult>(`${this.apiUrl}/pdfs/ingest`, formData);
  }

  getPdfs(): Observable<StoredPDF[]> {
    return this.http.get<StoredPDF[]>(`${this.apiUrl}/pdfs`);
  }

  summarizePdfs(model: string, apiKey: string, fileNames: string[]): Observable<PDFSummaryResult> {
    const body: Record<string, unknown> = {
      model,
      file_names: fileNames,
    };

    if (apiKey.trim()) {
      body.api_key = apiKey.trim();
    }

    return this.http.post<PDFSummaryResult>(`${this.apiUrl}/pdfs/summarize`, body);
  }

  getQuestions(chapterId: number): Observable<QuizQuestion[]> {
    return this.http.get<QuizQuestion[]>(`${this.apiUrl}/chapters/${chapterId}/questions`);
  }

  submitQuiz(chapterId: number, answers: number[][]): Observable<QuizResult> {
    return this.http.post<QuizResult>(`${this.apiUrl}/quiz/submit`, {
      chapter_id: chapterId,
      answers
    });
  }

  deleteChapter(id: number): Observable<void> {
    return this.http.delete<void>(`${this.apiUrl}/chapters/${id}`);
  }

  hasSavedApiKey(): Observable<boolean> {
    return this.http.get<{ is_saved: boolean }>(`${this.apiUrl}/settings/openai-key-status`).pipe(
      map(res => res.is_saved)
    );
  }

  clearApiKey(): Observable<void> {
    return this.http.delete<void>(`${this.apiUrl}/settings/openai-key`);
  }
}
