# asana-client Specification

## Purpose

Defines how the tool reads and writes an Asana project over the REST API: what it retries, what it refuses to trust, and what each write sends.

## Requirements

### Requirement: Safe retries

The client SHALL retry a request answered with 429 after waiting the seconds in `Retry-After`. It SHALL retry 5xx answers and connection errors with increasing, randomized waits, except when creating a task or a section, which it SHALL NOT repeat. It SHALL make at most 5 attempts per request, SHALL fail without waiting when asked to wait over 2 minutes, and SHALL stop waiting when its context is cancelled.

#### Scenario: Rate limited
- **WHEN** Asana answers 429 with `Retry-After: 30` and then succeeds
- **THEN** the client waits 30 seconds before the second request and returns its result

#### Scenario: Server fault while reading
- **WHEN** a read is answered 503 and then succeeds
- **THEN** the client returns the result

#### Scenario: Server fault while creating
- **WHEN** creating a task is answered 502
- **THEN** the client sends no second request and returns an error saying the task may exist

#### Scenario: Cancelled while waiting
- **WHEN** the context is cancelled during a wait
- **THEN** the call returns the cancellation error without another request

### Requirement: Complete project snapshot

The client SHALL read all pages, 100 objects at a time, of a project's sections, custom field settings with their options, and tasks, completed ones included. It SHALL return an error and no snapshot when any page fails. Each task SHALL carry its section in the requested project, its dependencies and its text, number and option values.

#### Scenario: Several pages
- **WHEN** the tasks span three pages
- **THEN** the snapshot holds the tasks of all three in order

#### Scenario: Later page fails
- **WHEN** the second page of tasks is answered 400
- **THEN** the client returns an error and no snapshot

#### Scenario: Task in two projects
- **WHEN** a task belongs to the requested project and another one
- **THEN** its section is the one in the requested project

### Requirement: Project writes

The client SHALL create and rename sections, create tasks and milestones in a given project and section with one request, update only the task fields given, move a task to a section, and add and remove task dependencies.

#### Scenario: Create a milestone
- **WHEN** a task is created with subtype `milestone` in a section
- **THEN** one request carries `resource_subtype` `milestone`, the project and the section

#### Scenario: Partial update
- **WHEN** an update sets only `completed`
- **THEN** the request body holds no other task field

#### Scenario: Clear a due date
- **WHEN** an update sets an empty due date
- **THEN** the request sends `due_on` as null

### Requirement: Token stays private

The client SHALL send the token only as a bearer header, and its errors SHALL NOT contain it.

#### Scenario: Rejected token
- **WHEN** Asana answers 401
- **THEN** the error gives the status and Asana's message, without the token

### Requirement: Number field format

The project snapshot SHALL give each number field's display format as Asana reports it, so that a percentage field can be told from a plain one. The output of `inspect` SHALL NOT change.

#### Scenario: Percentage field
- **WHEN** a project has a number field with format `percentage`
- **THEN** the snapshot's field has format `percentage`

